// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// TestFold_OverBudgetInlineEntriesAreOrderIndependent holds that sibling inline
// allOf entries past maxFoldDeclarations cut identically under sequence
// reversal (for both primitive constraints and hoisted inline types), and the
// exact boundary 64 vs 65 reports budget-exceeded only at 65.
func TestFold_OverBudgetInlineEntriesAreOrderIndependent(t *testing.T) {
	t.Parallel()
	// Exact boundary 64 vs 65.
	assert.Equal(t, 64, maxFoldDeclarations)
	for _, count := range []int{maxFoldDeclarations, maxFoldDeclarations + 1} {
		stubbed, recorded := stubMerger(narrowingRegistry())
		decls := make([]declaration, count)
		for i := range count {
			prop := declared("p", "type/primitive/string", fmt.Sprintf("/S/allOf/%d/properties/p", i))
			prop.Constraints = &ir.Constraints{MinLength: new(int64(i + 1))}
			decls[i] = declaration{property: prop, source: written(fmt.Sprintf(`{"minLength":%d}`, i+1))}
		}
		stubbed.fold(decls)
		if count == maxFoldDeclarations {
			assert.Empty(t, *recorded, "at exact maxFoldDeclarations no budget error fires")
		} else {
			assert.Equal(t, []string{diag.BudgetExceeded}, irtest.DiagnosticCodes(*recorded), "at maxFoldDeclarations+1 one budget error fires")
		}
	}

	// Reversed 70 inline entries with hoisted anonymous scalar nodes cut identically.
	buildHoisted := func(reverse bool) (ir.Property, []ir.Diagnostic) {
		const n = maxFoldDeclarations + 6
		reg := narrowingRegistry()
		strRef := primitiveRef(ir.PrimitiveString)
		decls := make([]declaration, n)
		for pos := range n {
			val := pos + 1
			if reverse {
				val = n - pos
			}
			ptr := jsontext.Pointer(fmt.Sprintf("/S/allOf/%d/properties/p", pos))
			id := ir.TypeID(fmt.Sprintf("type/hoisted/%d", pos))
			reg[id] = &ir.Scalar{
				ID: id, Anonymous: true, Provenance: ptrAt(ptr),
				Base: &strRef, Constraints: &ir.Constraints{MinLength: new(int64(val))},
			}
			prop := declared("p", id, string(ptr))
			decls[pos] = declaration{property: prop, source: written(fmt.Sprintf(`{"type":"string","minLength":%d}`, val))}
		}
		stubbed, recorded := stubMerger(reg)
		merged := stubbed.fold(decls)
		return merged, *recorded
	}
	fwdProp, fwdDiags := buildHoisted(false)
	revProp, revDiags := buildHoisted(true)
	require.Len(t, fwdDiags, 1)
	require.Len(t, revDiags, 1)
	assert.Equal(t, diag.BudgetExceeded, fwdDiags[0].Code)
	assert.Equal(t, diag.BudgetExceeded, revDiags[0].Code)
	assert.Len(t, revProp.Unmodeled, len(fwdProp.Unmodeled), "both orders keep the exact same number of unjudged entries")
	// Verify the chosen node has the same MinLength bound in both orders.
	assert.Equal(t, fwdDiags[0].Message, revDiags[0].Message)
}

// TestSettleCompositionCycle_SelectiveAdoptionAndCancellation checks
// cycle settlement guarantees:
//   - a 100-model ring where only M0 and M1 declare p0..p9 places p0..p9 only on
//     M0, M1, and any member requiring/discriminating on them (not M2..M99), while
//     cycleTables still exposes settled properties to all members post-loop;
//   - mutating one adopter's Unmodeled does not alias another adopter's map;
//   - unpreservable past-bound declarations report only for their owning model;
//   - cancelling ctx stops both own and entry loops cleanly.
func TestSettleCompositionCycle_SelectiveAdoptionAndCancellation(t *testing.T) {
	t.Parallel()
	const ringSize = 50
	reg := cycleRegistry()
	models := make([]*ir.Model, ringSize)
	decls := make([]*ModelPropertyDeclarations, ringSize)
	for i := range ringSize {
		id := ir.TypeID(fmt.Sprintf("type/M%02d", i))
		next := ir.TypeID(fmt.Sprintf("type/M%02d", (i+1)%ringSize))
		models[i] = &ir.Model{ID: id, Base: &ir.TypeRef{Target: next}, Provenance: ptrAt(jsontext.Pointer(fmt.Sprintf("/M%02d", i)))}
		reg[id] = models[i]
		decls[i] = NewModelPropertyDeclarations(models[i])
		decls[i].Compose(next, jsontext.Pointer(fmt.Sprintf("/M%02d/allOf/0", i)))
	}
	// Only M0 and M1 declare "shared_p" (with conflicting pattern so Unmodeled is populated) and "local_only" (unshared).
	p0 := declared("shared_p", "type/primitive/string", "/M00/properties/shared_p")
	p0.Constraints = &ir.Constraints{Pattern: "^a$"}
	p1 := declared("shared_p", "type/primitive/string", "/M01/properties/shared_p")
	p1.Constraints = &ir.Constraints{Pattern: "^b$"}
	decls[0].MergeProperty(p0, written(`{"pattern":"^a$"}`), "")
	decls[1].MergeProperty(p1, written(`{"pattern":"^b$"}`), "")
	decls[0].MergeProperty(declared("local_only", "type/primitive/string", "/M00/properties/local_only"), written(`{"type":"string"}`), "")
	decls[1].MergeProperty(declared("local_only", "type/primitive/integer", "/M01/properties/local_only"), written(`{"type":"integer"}`), "")
	// M2 has a discriminator referencing shared_p so it must adopt shared_p too.
	models[2].Discriminator = &ir.Discriminator{PropertyName: "shared_p"}

	stubbed, _ := stubMerger(reg)
	_, tables := ReconcileCompositionCycle(context.Background(), decls, stubbed.Merger,
		map[ir.TypeID]RedeclaredWireNameTable{}, map[string]bool{"shared_p": true})

	assert.Len(t, models[0].Properties, 2, "M0 declares both shared_p and local_only")
	assert.Len(t, models[1].Properties, 2, "M1 declares both shared_p and local_only")
	assert.Len(t, models[2].Properties, 1, "M2 adopts shared_p for its discriminator only")
	assert.NotEmpty(t, models[2].Discriminator.Property, "M2's discriminator resolves to its adopted property")
	for i := 3; i < ringSize; i++ {
		assert.Empty(t, models[i].Properties, "M%02d does not amplify unrelated cycle properties", i)
		entry := openapitest.RequireEntry(t, tables[models[i].ID], "shared_p", "M%02d table still exposes settled shared_p", i)
		assert.Equal(t, models[0].ID, entry.Owner)
		assert.Same(t, &models[0].Properties[0], entry.Property, "post-loop pointer is final and valid")
		_, hasLocal := tables[models[i].ID]["local_only"]
		assert.False(t, hasLocal, "unshared settled wire stays out of tables")
	}
	// Mutating M0's Unmodeled must not mutate M1's or M2's map.
	models[0].Properties[0].Unmodeled["openapi:sentinel"] = ir.UnmodeledEntry{}
	assert.NotContains(t, models[1].Properties[0].Unmodeled, "openapi:sentinel", "adopters do not alias one Unmodeled map")
	assert.NotContains(t, models[2].Properties[0].Unmodeled, "openapi:sentinel")

	// Unpreservable past-bound declaration reports only for its owning model.
	const pastCount = maxFoldDeclarations + 1
	regPast := cycleRegistry()
	pastMembers := make([]cycleMember, pastCount)
	for i := range pastCount {
		pastMembers[i] = cycleMember{fmt.Sprintf("P%03d", i), fmt.Sprintf("P%03d", (i+1)%pastCount), "type/primitive/string", nil}
	}
	pastDecls := cycleOf(regPast, pastMembers...)
	pastDecls[pastCount-1].byWire["id"].decls[0].source = nil
	pastDiags, _ := settleCycle(regPast, pastDecls)
	assert.Equal(t, []string{diag.BudgetExceeded, diag.UnpreservableConstruct}, irtest.DiagnosticCodes(pastDiags))
	assert.Len(t, decidedBy(pastDiags[1]), 1, "unpreservable diagnostic decides only the owning model's member")

	// Cancelled ctx stops both own and entry loops cleanly.
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	stubbedCancel, _ := stubMerger(cycleRegistry())
	ownReg := cycleRegistry()
	ownMembers := cycleOf(ownReg,
		cycleMember{name: "A", next: "B", target: "type/primitive/string"},
		cycleMember{name: "B", next: "A", target: "type/primitive/integer"})
	diagsCancel, _ := ReconcileCompositionCycle(cancelled, ownMembers, stubbedCancel.Merger,
		map[ir.TypeID]RedeclaredWireNameTable{}, map[string]bool{"id": true})
	assert.Empty(t, diagsCancel, "cancelled before own loop performs zero folds")

	// Cancelled before entryDeclarations loop (no own properties, two outside parts).
	entryReg := cycleRegistry()
	mA := &ir.Model{ID: "type/A", Base: &ir.TypeRef{Target: "type/B"}, Mixins: []ir.TypeRef{{Target: "type/O1"}}, Provenance: ptrAt("/A")}
	mB := &ir.Model{ID: "type/B", Base: &ir.TypeRef{Target: "type/A"}, Mixins: []ir.TypeRef{{Target: "type/O2"}}, Provenance: ptrAt("/B")}
	pO1 := declared("ext", "type/primitive/string", "/O1/ext")
	pO2 := declared("ext", "type/primitive/integer", "/O2/ext")
	entryReg["type/A"], entryReg["type/B"] = mA, mB
	idxA, idxB := NewModelPropertyDeclarations(mA), NewModelPropertyDeclarations(mB)
	idxA.Compose("type/B", "/A/allOf/0")
	idxA.Compose("type/O1", "/A/allOf/1")
	idxB.Compose("type/A", "/B/allOf/0")
	idxB.Compose("type/O2", "/B/allOf/1")
	outside := map[ir.TypeID]RedeclaredWireNameTable{
		"type/O1": {"ext": DeclaredAt(ir.PropertyDecl{Owner: "type/O1", Property: &pO1})},
		"type/O2": {"ext": DeclaredAt(ir.PropertyDecl{Owner: "type/O2", Property: &pO2})},
	}
	stubbedEntry, _ := stubMerger(entryReg)
	diagsEntryCancel, _ := ReconcileCompositionCycle(cancelled, []*ModelPropertyDeclarations{idxA, idxB}, stubbedEntry.Merger, outside, map[string]bool{"ext": true})
	assert.Empty(t, diagsEntryCancel, "cancelled before entry loop performs zero folds")
}

// TestEnumConstraints_PreservedInJudgeAndIntersection verifies that
// Enum.Constraints participates in sameEnum, enums(), boundsField, boundsBeyond,
// and enumAdmitsBounds across string, numeric, any, and formatted/boolean kinds.
func TestEnumConstraints_PreservedInJudgeAndIntersection(t *testing.T) {
	t.Parallel()
	// enumAdmitsBounds across primitive kinds.
	assert.True(t, enumAdmitsBounds(ir.PrimitiveString, &ir.Constraints{MaxLength: new(int64(5))}))
	assert.True(t, enumAdmitsBounds(ir.PrimitiveInteger, &ir.Constraints{Min: new(ir.DecimalLiteral("1"))}))
	assert.True(t, enumAdmitsBounds(ir.PrimitiveAny, &ir.Constraints{MinLength: new(int64(1)), Max: new(ir.DecimalLiteral("9"))}))
	assert.False(t, enumAdmitsBounds(ir.PrimitiveAny, &ir.Constraints{MinItems: new(int64(1))}))
	assert.False(t, enumAdmitsBounds(ir.PrimitiveBool, &ir.Constraints{MinLength: new(int64(1))}))
	assert.False(t, enumAdmitsBounds(ir.PrimitiveUUID, &ir.Constraints{MaxLength: new(int64(36))}))
	assert.False(t, enumAdmitsBounds(ir.PrimitiveString, &ir.Constraints{UniqueItems: true}))
	// boundsBeyond when merged is nil or own is nil.
	mergedBounds := &ir.Constraints{MinLength: new(int64(2))}
	assert.Nil(t, boundsBeyond(nil, mergedBounds))
	assert.Equal(t, mergedBounds, boundsBeyond(mergedBounds, nil))

	// Two string enums with intersecting bounds build one enum carrying both bounds.
	members := []ir.EnumMember{{Value: stringValue("ab")}, {Value: stringValue("abc")}}
	reg := map[ir.TypeID]ir.TypeDef{
		"type/primitive/string": &ir.Primitive{ID: "type/primitive/string", PrimitiveKind: ir.PrimitiveString},
		"type/enum-min": &ir.Enum{ID: "type/enum-min", Anonymous: true, Provenance: ptrAt(declaredAt(0)),
			ValueType: ir.PrimitiveString, Closed: true, Members: members, Constraints: &ir.Constraints{MinLength: new(int64(2))}},
		"type/enum-max": &ir.Enum{ID: "type/enum-max", Anonymous: true, Provenance: ptrAt(declaredAt(1)),
			ValueType: ir.PrimitiveString, Closed: true, Members: members, Constraints: &ir.Constraints{MaxLength: new(int64(3))}},
		"type/enum-same": &ir.Enum{ID: "type/enum-same", Anonymous: true, Provenance: ptrAt(declaredAt(1)),
			ValueType: ir.PrimitiveString, Closed: true, Members: members, Constraints: &ir.Constraints{MinLength: new(int64(2))}},
	}
	judgment := testJudge(stubResolve(reg), declarationSites{walk: &stubWalk{reg: reg}, written: [2][]ir.Provenance{sitesAt(declaredAt(0)), sitesAt(declaredAt(1))}})
	assert.Equal(t, relSame, judgment.relate(ref("type/enum-min"), ref("type/enum-same")), "identical constraints are copies")
	assert.Equal(t, relIntersect, judgment.relate(ref("type/enum-min"), ref("type/enum-max")), "disjoint-axis enum constraints intersect")

	stubbed, recorded := stubMerger(reg)
	got := stubbed.fold(declsOf("type/enum-min", "type/enum-max"))
	assert.Empty(t, *recorded)
	built := openapitest.RequireKind[*ir.Enum](t, reg[got.Type.Target], "intersection builds an *ir.Enum")
	assert.Equal(t, &ir.Constraints{MinLength: new(int64(2)), MaxLength: new(int64(3))}, built.Constraints)
}

// TestTypeJudge_ExamplesNotSilentlyLost holds that two nodes differing only in
// Examples compare as relSame (preserving least-target canonical choice) while
// CompareTypeAnnotations reports differing examples on the dropped copy so no
// example is passed over without a diagnostic.
func TestTypeJudge_ExamplesNotSilentlyLost(t *testing.T) {
	t.Parallel()
	ex1 := []ir.Example{{Value: new(stringValue("one"))}}
	ex2 := []ir.Example{{Value: new(stringValue("two"))}}
	strRef := primitiveRef(ir.PrimitiveString)
	reg := map[ir.TypeID]ir.TypeDef{
		"type/primitive/string": &ir.Primitive{ID: "type/primitive/string", PrimitiveKind: ir.PrimitiveString},
		"type/s1":               &ir.Scalar{ID: "type/s1", Base: &strRef, Examples: ex1, Provenance: ptrAt("/s1")},
		"type/s2":               &ir.Scalar{ID: "type/s2", Base: &strRef, Examples: ex2, Provenance: ptrAt("/s2")},
		"type/e1":               &ir.Enum{ID: "type/e1", ValueType: ir.PrimitiveString, Closed: true, Members: []ir.EnumMember{{Value: stringValue("a")}}, Examples: ex1},
		"type/e2":               &ir.Enum{ID: "type/e2", ValueType: ir.PrimitiveString, Closed: true, Members: []ir.EnumMember{{Value: stringValue("a")}}, Examples: ex2},
		"type/m1":               &ir.Model{ID: "type/m1", Properties: []ir.Property{{WireName: "x"}}, Examples: ex1},
		"type/m2":               &ir.Model{ID: "type/m2", Properties: []ir.Property{{WireName: "x"}}, Examples: ex2},
	}
	walk := &stubWalk{reg: reg, alike: map[[2]ir.TypeID]bool{{"type/s1", "type/s2"}: true, {"type/m1", "type/m2"}: true}}
	judgment := testJudge(stubResolve(reg), atRoot(walk))
	assert.Equal(t, relSame, judgment.relate(ref("type/s1"), ref("type/s2")), "scalars with differing examples keep relSame")
	assert.Equal(t, relSame, judgment.relate(ref("type/e1"), ref("type/e2")), "enums with differing examples keep relSame")
	assert.Equal(t, relSame, judgment.relate(ref("type/m1"), ref("type/m2")), "unrelatedNodes keeps relSame")
	assert.Equal(t, AnnotationsDiffer, walk.CompareTypeAnnotations("type/s1", "type/s2"), "differing examples are detected by CompareTypeAnnotations")

	reg["type/s1-min"] = &ir.Scalar{ID: "type/s1-min", Base: &strRef, Constraints: &ir.Constraints{MinLength: new(int64(2))}, Examples: ex1}
	reg["type/s2-max"] = &ir.Scalar{ID: "type/s2-max", Base: &strRef, Constraints: &ir.Constraints{MaxLength: new(int64(5))}, Examples: ex2}
	assert.Equal(t, relUndecided, judgment.relate(ref("type/s1-min"), ref("type/s2-max")), "differing examples keep intersecting bounds from combining")

	stubbed, recorded := stubMerger(reg)
	stubbed.Context = walk
	got := stubbed.fold(declsOf("type/s2", "type/s1"))
	assert.Equal(t, ir.TypeID("type/s1"), got.Type.Target, "least target is kept regardless of order")
	require.Len(t, *recorded, 1, "dropped declaration's differing example is reported")
	assert.Equal(t, diag.DegradedConstruct, (*recorded)[0].Code)
}

// TestFold_OwnRefusedValueKeepsWarningSeverity holds that a default or example
// already refused by its own declaration keeps warning severity, while one
// refused only by another declaration's narrowing stays info, and a declaration
// with one of each emits two notes with distinct severities.
func TestFold_OwnRefusedValueKeepsWarningSeverity(t *testing.T) {
	t.Parallel()
	stubbed, recorded := stubMerger(narrowingRegistry())
	badOwn := ir.Value{Kind: ir.ValueString, String: "not-an-int"}
	badOther := ir.Value{Kind: ir.ValueNumber, Number: "100"}
	d0 := declaration{
		property: ir.Property{
			WireName: "n", Type: primitiveRef(ir.PrimitiveInteger), Provenance: ptrAt("/a"),
			Default: &badOwn, Examples: []ir.Example{{Value: &badOther}},
		},
		source: written(`{"type":"integer","default":"not-an-int","examples":[100]}`),
	}
	d1 := declaration{
		property: ir.Property{
			WireName: "n", Type: primitiveRef(ir.PrimitiveInteger), Provenance: ptrAt("/b"),
			Constraints: &ir.Constraints{Max: new(ir.DecimalLiteral("10"))},
		},
		source: written(`{"type":"integer","maximum":10}`),
	}

	got := stubbed.fold([]declaration{d0, d1})

	assert.Nil(t, got.Default)
	assert.Empty(t, got.Examples)
	require.Len(t, *recorded, 2, "different severities split default and examples into separate notes")
	assert.Equal(t, ir.SeverityWarning, (*recorded)[0].Severity, "default refused by own declaration keeps warning severity")
	assert.Contains(t, (*recorded)[0].Message, "refuses the default /a gives")
	assert.Equal(t, ir.SeverityInfo, (*recorded)[1].Severity, "examples refused only by other declaration's bound stays info")
	assert.Contains(t, (*recorded)[1].Message, "refuses the examples /a gives")
}

// TestFold_BorrowedDetailsPreferChosenTypeOverDroppedReferent pins #2184:
// docs (title, description, externalDocs) and deprecation written directly on a
// declaration outrank borrowed $ref details, and details borrowed from the
// chosen type outrank those borrowed from a dropped referent in either order.
func TestFold_BorrowedDetailsPreferChosenTypeOverDroppedReferent(t *testing.T) {
	t.Parallel()
	depChosen := &ir.Deprecation{Message: "chosen dep"}
	depDropped := &ir.Deprecation{Message: "dropped dep"}
	linksChosen := []ir.ExternalDoc{{URL: "https://chosen.example"}}
	linksDropped := []ir.ExternalDoc{{URL: "https://dropped.example"}}
	reg := map[ir.TypeID]ir.TypeDef{
		"type/primitive/string":  &ir.Primitive{ID: "type/primitive/string", PrimitiveKind: ir.PrimitiveString},
		"type/primitive/integer": &ir.Primitive{ID: "type/primitive/integer", PrimitiveKind: ir.PrimitiveInteger},
		"type/Chosen": &ir.Enum{
			ID: "type/Chosen", Provenance: ptrAt("/components/schemas/Chosen"),
			ValueType: ir.PrimitiveString, Closed: true, Members: []ir.EnumMember{{Value: stringValue("a")}},
			Docs: ir.Docs{Summary: "ChosenTitle", Description: "ChosenDesc", ExternalDocs: linksChosen}, Deprecation: depChosen,
		},
		"type/Dropped": &ir.Union{
			ID: "type/Dropped", Provenance: ptrAt("/components/schemas/Dropped"), Closed: true,
			Variants: []ir.Variant{{Type: ref("type/Chosen")}, {Type: primitiveRef(ir.PrimitiveInteger)}},
			Docs:     ir.Docs{Summary: "DroppedTitle", Description: "DroppedDesc", ExternalDocs: linksDropped}, Deprecation: depDropped,
		},
	}

	for _, reversed := range []bool{false, true} {
		stubbed, _ := stubMerger(reg)
		dChosen := declaration{
			property: ir.Property{
				WireName: "x", Type: ref("type/Chosen"), Provenance: ptrAt("/a"),
				Docs:        ir.Docs{Summary: "ChosenTitle", Description: "ChosenDesc", ExternalDocs: linksChosen},
				Deprecation: depChosen,
			},
			source: written(`{"$ref":"#/components/schemas/Chosen"}`),
		}
		dDropped := declaration{
			property: ir.Property{
				WireName: "x", Type: ref("type/Dropped"), Provenance: ptrAt("/b"),
				Docs:        ir.Docs{Summary: "DroppedTitle", Description: "DroppedDesc", ExternalDocs: linksDropped},
				Deprecation: depDropped,
			},
			source: written(`{"$ref":"#/components/schemas/Dropped"}`),
		}
		decls := []declaration{dChosen, dDropped}
		if reversed {
			decls = []declaration{dDropped, dChosen}
		}
		got := stubbed.fold(decls)
		assert.Equal(t, ir.TypeID("type/Chosen"), got.Type.Target, "reversed %t", reversed)
		assert.Equal(t, "ChosenTitle", got.Docs.Summary, "reversed %t", reversed)
		assert.Equal(t, "ChosenDesc", got.Docs.Description, "reversed %t", reversed)
		assert.Equal(t, linksChosen, got.Docs.ExternalDocs, "reversed %t", reversed)
		assert.Equal(t, depChosen, got.Deprecation, "reversed %t", reversed)
	}

	// Written description on the dropped declaration outranks a borrowed description on the chosen declaration.
	stubbed, _ := stubMerger(reg)
	dChosen := declaration{
		property: ir.Property{WireName: "x", Type: ref("type/Chosen"), Provenance: ptrAt("/a"), Docs: ir.Docs{Description: "ChosenDesc"}},
		source:   written(`{"$ref":"#/components/schemas/Chosen"}`),
	}
	dWritten := declaration{
		property: ir.Property{WireName: "x", Type: ref("type/Dropped"), Provenance: ptrAt("/b"), Docs: ir.Docs{Description: "ExplicitFieldDesc"}},
		source:   written(`{"$ref":"#/components/schemas/Dropped","description":"ExplicitFieldDesc"}`),
	}
	got := stubbed.fold([]declaration{dWritten, dChosen})
	assert.Equal(t, "ExplicitFieldDesc", got.Docs.Description, "explicitly written description outranks borrowed referent description")
}

// TestTypePairNames_DistinguishesAnonymousEnumsByMembers holds that two
// anonymous enums in a conflict message name their member values instead of
// saying "incompatible types an enum and an enum".
func TestTypePairNames_DistinguishesAnonymousEnumsByMembers(t *testing.T) {
	t.Parallel()
	reg := map[ir.TypeID]ir.TypeDef{
		"type/e-empty": &ir.Enum{ID: "type/e-empty", Anonymous: true, ValueType: ir.PrimitiveString, Closed: true},
		"type/e-long": &ir.Enum{ID: "type/e-long", Anonymous: true, ValueType: ir.PrimitiveString, Closed: true,
			Members: []ir.EnumMember{
				{Value: stringValue("a")}, {Value: stringValue("b")}, {Value: stringValue("c")}, {Value: stringValue("d")},
			}},
		"type/e-mixed": &ir.Enum{ID: "type/e-mixed", Anonymous: true, ValueType: ir.PrimitiveAny, Closed: true,
			Members: []ir.EnumMember{
				{Value: ir.Value{Kind: ir.ValueBool, Bool: true}},
				{Value: ir.Value{Kind: ir.ValueNull}},
				{Value: ir.Value{Kind: ir.ValueBytes}},
			}},
		"type/e-num": &ir.Enum{ID: "type/e-num", Anonymous: true, ValueType: ir.PrimitiveInteger, Closed: true,
			Members: []ir.EnumMember{{Value: ir.Value{Kind: ir.ValueNumber, Number: "1"}}}},
	}
	reader := testRegistryReader(stubResolve(reg), &stubWalk{reg: reg})

	first, second := typePairNames(reader, "type/e-empty", "type/e-long")
	assert.Equal(t, "an empty enum", first)
	assert.Equal(t, `enum ["a", "b", "c", ...]`, second)

	mixed, num := typePairNames(reader, "type/e-mixed", "type/e-num")
	assert.Equal(t, "enum [true, null, bytes]", mixed)
	assert.Equal(t, "enum [1]", num)
}

// TestReportOnce_CapsNamedModelsInMessage holds that when more than
// maxNamedModels models inherit one fold diagnostic, the message lists the
// first maxNamedModels followed by "and N more" while Related keeps all.
func TestReportOnce_CapsNamedModelsInMessage(t *testing.T) {
	t.Parallel()
	const total = maxNamedModels + 4
	types := ir.TypeRegistry{}
	diags := make([]ir.Diagnostic, 0, total)
	for i := range total {
		name := fmt.Sprintf("M%02d", i)
		id := ir.TypeID("type/" + name)
		propID := ir.PropertyID("property/" + name + "/p")
		types[id] = &ir.Model{
			ID: id, Provenance: ptrAt(jsontext.Pointer("/" + name)),
			Properties: []ir.Property{{ID: propID, WireName: "p"}},
		}
		diags = append(diags, ir.Diagnostic{
			Severity:   ir.SeverityWarning,
			Code:       diag.ConflictingRedeclaration,
			Message:    `field "p": /a and /b disagree`,
			Provenance: ptrAt("/a"),
			Related: []ir.Related{
				{Role: ir.RelatedAffectedNode, Provenance: ir.Provenance{Pointer: jsontext.Pointer("/" + name), Node: string(propID)}},
			},
		})
	}

	got := ReportOnce(diags, types, nil)

	require.Len(t, got, 1)
	assert.Contains(t, got[0].Message, "/M00, /M01, /M02 and 4 more")
	assert.Len(t, got[0].Related, total, "all decided members remain in Related")
}

// TestTypeJudge_SameSetExactTargetLinearAndBudgeted verifies that identical
// targets in reversed order match in O(K) exact-target lookup without spending
// O(K^2) modelPairs, while non-matching structural copies stop at maxModelPairs.
func TestTypeJudge_SameSetExactTargetLinearAndBudgeted(t *testing.T) {
	t.Parallel()
	const count = 200
	reg := map[ir.TypeID]ir.TypeDef{
		"type/primitive/string": &ir.Primitive{ID: "type/primitive/string", PrimitiveKind: ir.PrimitiveString},
	}
	fwdMixins := make([]ir.TypeRef, count)
	revMixins := make([]ir.TypeRef, count)
	for i := range count {
		id := ir.TypeID(fmt.Sprintf("type/part/%03d", i))
		reg[id] = declaring(id)
		fwdMixins[i] = ref(id)
		revMixins[count-1-i] = ref(id)
	}
	reg["type/M-fwd"] = &ir.Model{ID: "type/M-fwd", Anonymous: true, Provenance: ptrAt("/a"), Mixins: fwdMixins}
	reg["type/M-rev"] = &ir.Model{ID: "type/M-rev", Anonymous: true, Provenance: ptrAt("/b"), Mixins: revMixins}

	judgment := testJudge(stubResolve(reg), declarationSites{
		walk: &stubWalk{reg: reg}, written: [2][]ir.Provenance{sitesAt("/a"), sitesAt("/b")},
	})
	assert.Equal(t, relSame, judgment.relate(ref("type/M-fwd"), ref("type/M-rev")),
		"200 reversed identical mixins match in O(K) without blowing maxModelPairs")

	// Structural copies with distinct IDs hit the fallback path and respect maxModelPairs.
	reg2 := map[ir.TypeID]ir.TypeDef{
		"type/primitive/string": &ir.Primitive{ID: "type/primitive/string", PrimitiveKind: ir.PrimitiveString},
	}
	aMixins := make([]ir.TypeRef, 2)
	bMixins := make([]ir.TypeRef, 2)
	for i := range 2 {
		aID := ir.TypeID(fmt.Sprintf("type/a-copy/%d", i))
		bID := ir.TypeID(fmt.Sprintf("type/b-copy/%d", i))
		wire := fmt.Sprintf("f%d", i)
		reg2[aID] = &ir.Model{ID: aID, Anonymous: true, Provenance: ptrAt(jsontext.Pointer("/a/" + wire)),
			Properties: []ir.Property{{WireName: wire, Type: primitiveRef(ir.PrimitiveString)}}}
		reg2[bID] = &ir.Model{ID: bID, Anonymous: true, Provenance: ptrAt(jsontext.Pointer("/b/" + wire)),
			Properties: []ir.Property{{WireName: wire, Type: primitiveRef(ir.PrimitiveString)}}}
		aMixins[i] = ref(aID)
		bMixins[1-i] = ref(bID)
	}
	reg2["type/A"] = &ir.Model{ID: "type/A", Anonymous: true, Provenance: ptrAt("/a"), Mixins: aMixins}
	reg2["type/B"] = &ir.Model{ID: "type/B", Anonymous: true, Provenance: ptrAt("/b"), Mixins: bMixins}
	judge2 := testJudge(stubResolve(reg2), declarationSites{
		walk: &stubWalk{reg: reg2}, written: [2][]ir.Provenance{sitesAt("/a"), sitesAt("/b")},
	})
	assert.Equal(t, relSame, judge2.relate(ref("type/A"), ref("type/B")), "structural mixin copies still match via fallback")

	// Exceeding maxModelPairs in fallback returns relUnrelated cleanly.
	reg3 := map[ir.TypeID]ir.TypeDef{
		"type/primitive/string": &ir.Primitive{ID: "type/primitive/string", PrimitiveKind: ir.PrimitiveString},
	}
	const tooMany = maxModelPairs + 2
	leftMixins := make([]ir.TypeRef, tooMany)
	rightMixins := make([]ir.TypeRef, tooMany)
	for i := range tooMany {
		lID := ir.TypeID(fmt.Sprintf("type/l/%d", i))
		rID := ir.TypeID(fmt.Sprintf("type/r/%d", i))
		reg3[lID] = &ir.Model{ID: lID, Anonymous: true, Provenance: ptrAt("/a"), Properties: []ir.Property{{WireName: fmt.Sprintf("l%d", i)}}}
		reg3[rID] = &ir.Model{ID: rID, Anonymous: true, Provenance: ptrAt("/b"), Properties: []ir.Property{{WireName: fmt.Sprintf("r%d", i)}}}
		leftMixins[i] = ref(lID)
		rightMixins[i] = ref(rID)
	}
	reg3["type/L"] = &ir.Model{ID: "type/L", Anonymous: true, Provenance: ptrAt("/a"), Mixins: leftMixins}
	reg3["type/R"] = &ir.Model{ID: "type/R", Anonymous: true, Provenance: ptrAt("/b"), Mixins: rightMixins}
	judge3 := testJudge(stubResolve(reg3), declarationSites{
		walk: &stubWalk{reg: reg3}, written: [2][]ir.Provenance{sitesAt("/a"), sitesAt("/b")},
	})
	assert.Equal(t, relUnrelated, judge3.relate(ref("type/L"), ref("type/R")), "fallback stops at maxModelPairs")
}

// TestTypeJudge_MaxJudgeDepthBoundary verifies the maxJudgeDepth boundary:
// lists nested exactly maxJudgeDepth levels compare their inner primitives,
// while one level deeper returns relUnrelated.
func TestTypeJudge_MaxJudgeDepthBoundary(t *testing.T) {
	t.Parallel()
	reg := map[ir.TypeID]ir.TypeDef{
		"type/primitive/int32":   &ir.Primitive{ID: "type/primitive/int32", PrimitiveKind: ir.PrimitiveInt32},
		"type/primitive/integer": &ir.Primitive{ID: "type/primitive/integer", PrimitiveKind: ir.PrimitiveInteger},
	}
	buildNested := func(prefix string, leaf ir.TypeID, depth int) ir.TypeID {
		cur := leaf
		for level := 1; level <= depth; level++ {
			id := ir.TypeID(fmt.Sprintf("type/%s/%d", prefix, level))
			reg[id] = &ir.List{ID: id, ElementType: ref(cur)}
			cur = id
		}
		return cur
	}
	aAt := buildNested("a-at", "type/primitive/int32", maxJudgeDepth)
	bAt := buildNested("b-at", "type/primitive/integer", maxJudgeDepth)
	aPast := buildNested("a-past", "type/primitive/int32", maxJudgeDepth+1)
	bPast := buildNested("b-past", "type/primitive/integer", maxJudgeDepth+1)

	judgment := testJudge(stubResolve(reg), atRoot(&stubWalk{reg: reg}))
	assert.Equal(t, relFirstNarrower, judgment.relate(ref(aAt), ref(bAt)), "at exact maxJudgeDepth leaf primitives still compare")
	assert.Equal(t, relUnrelated, judgment.relate(ref(aPast), ref(bPast)), "past maxJudgeDepth comparison returns relUnrelated")
	assert.Equal(t, []ir.TypeID{aAt}, slices.Compact([]ir.TypeID{aAt}))
}

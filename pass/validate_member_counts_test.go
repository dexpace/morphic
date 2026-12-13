// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass_test

import (
	"encoding/json/jsontext"
	"fmt"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/costtest"
	"github.com/dexpace/morphic/ir"
)

// countedModel is a model of the ID id, composing base where it is set, of
// the member counts minimum and maximum, nil leaving one unset.
func countedModel(id ir.TypeID, base ir.TypeID, minimum, maximum *int64) *ir.Model {
	model := &ir.Model{ID: id, Provenance: provAt(string(id))}
	if base != "" {
		model.Base = &ir.TypeRef{Target: base}
	}
	if minimum != nil || maximum != nil {
		model.Constraints = &ir.Constraints{MinProperties: minimum, MaxProperties: maximum}
	}
	return model
}

// TestValidate_AModelsCountsAreIntersectedAcrossItsComposition holds
// pass.Validate to the member counts an instance of a model is held to, those
// of every model it composes along Base and Mixins (ir.PropertyCountBounds): a
// model whose intersection crosses admits no object, told by the first model
// whose intersection does, so one composing it, directly or through an alias,
// draws nothing, one composing what names no model tells its own, and a default
// is judged against the intersection, the second default of one model read off
// the intersection already read.
func TestValidate_AModelsCountsAreIntersectedAcrossItsComposition(t *testing.T) {
	t.Parallel()
	one, two := new(int64(1)), new(int64(2))
	doc := modelOf(
		property("property/a/own", ir.TypeRef{Target: "type/obj"}, defaulted(&ir.Value{Kind: ir.ValueObject})),
		property("property/a/via", ir.TypeRef{Target: "type/sub"}, defaulted(&ir.Value{Kind: ir.ValueObject})),
		property("property/a/again", ir.TypeRef{Target: "type/sub"}, defaulted(&ir.Value{Kind: ir.ValueObject})),
	)
	both := countedModel("type/both", "type/obj", nil, nil)
	both.Mixins = []ir.TypeRef{{Target: "type/cap"}}
	for _, typeDef := range []ir.TypeDef{
		countedModel("type/obj", "", two, nil),
		countedModel("type/cap", "", nil, one),
		countedModel("type/sub", "type/obj", nil, nil),
		both,
		countedModel("type/deeper", "type/both", nil, nil),
		&ir.Scalar{ID: "type/alias", Base: &ir.TypeRef{Target: "type/both"}, Provenance: provAt("type/alias")},
		countedModel("type/aliased", "type/alias", nil, nil),
		countedModel("type/over-a-scalar", ir.PrimitiveTypeID(ir.PrimitiveString), two, one),
		countedModel("type/over-absent", "type/absent", two, one),
	} {
		doc.Types[typeDef.Common().ID] = typeDef
	}

	assert.Empty(t, cmp.Diff([]finding{
		{"type/both", "bounds admit no object: none has at least 2 members and at most 1"},
		{"type/over-a-scalar", "bounds admit no object: none has at least 2 members and at most 1"},
		{"type/over-absent", "bounds admit no object: none has at least 2 members and at most 1"},
	}, found(t, doc, boundsCode), sortFindings(), cmp.AllowUnexported(finding{})),
		"a part naming no model leaves the model to tell its own (-want +got)")
	assert.Empty(t, cmp.Diff([]finding{
		{"property/a/again", "default lies outside the bounds declared for it"},
		{"property/a/own", "default lies outside the bounds declared for it"},
		{"property/a/via", "default lies outside the bounds declared for it"},
	}, found(t, doc, defaultCode), cmp.AllowUnexported(finding{})), "default findings (-want +got)")
}

// sortFindings returns a go-cmp option ordering finding slices by node and message.
func sortFindings() cmp.Option {
	return cmpopts.SortSlices(func(a, b finding) bool {
		return a.node < b.node || (a.node == b.node && a.message < b.message)
	})
}

// TestValidate_ScalarAliasMemberCountsAreReadWithoutModelCounts pins that when
// no Model declares MinProperties or MaxProperties and only Scalar aliases
// over models declare them, pass.Validate still intersects composed member
// counts, reports crossed models and crossed cycles, and judges defaults.
func TestValidate_ScalarAliasMemberCountsAreReadWithoutModelCounts(t *testing.T) {
	t.Parallel()
	one, two, three := new(int64(1)), new(int64(2)), new(int64(3))
	doc := modelOf(
		property("property/a/empty", ir.TypeRef{Target: "type/need-two"}, defaulted(&ir.Value{Kind: ir.ValueObject})),
	)
	crossed := &ir.Model{
		ID: "type/crossed", Provenance: provAt("type/crossed"),
		Base:   &ir.TypeRef{Target: "type/min-three"},
		Mixins: []ir.TypeRef{{Target: "type/max-one"}},
	}
	for _, typeDef := range []ir.TypeDef{
		&ir.Model{ID: "type/base", Provenance: provAt("type/base")},
		&ir.Scalar{ID: "type/min-two", Base: &ir.TypeRef{Target: "type/base"}, Constraints: &ir.Constraints{MinProperties: two}, Provenance: provAt("type/min-two")},
		&ir.Scalar{ID: "type/min-three", Base: &ir.TypeRef{Target: "type/base"}, Constraints: &ir.Constraints{MinProperties: three}, Provenance: provAt("type/min-three")},
		&ir.Scalar{ID: "type/max-one", Base: &ir.TypeRef{Target: "type/base"}, Constraints: &ir.Constraints{MaxProperties: one}, Provenance: provAt("type/max-one")},
		&ir.Model{ID: "type/need-two", Base: &ir.TypeRef{Target: "type/min-two"}, Provenance: provAt("type/need-two")},
		crossed,
		&ir.Model{ID: "type/cycA", Base: &ir.TypeRef{Target: "type/cycA-min"}, Provenance: provAt("type/cycA")},
		&ir.Scalar{ID: "type/cycA-min", Base: &ir.TypeRef{Target: "type/cycB"}, Constraints: &ir.Constraints{MinProperties: three}, Provenance: provAt("type/cycA-min")},
		&ir.Model{ID: "type/cycB", Base: &ir.TypeRef{Target: "type/cycB-max"}, Provenance: provAt("type/cycB")},
		&ir.Scalar{ID: "type/cycB-max", Base: &ir.TypeRef{Target: "type/cycA"}, Constraints: &ir.Constraints{MaxProperties: one}, Provenance: provAt("type/cycB-max")},
	} {
		doc.Types[typeDef.Common().ID] = typeDef
	}

	assert.Empty(t, cmp.Diff([]finding{
		{"type/crossed", "bounds admit no object: none has at least 3 members and at most 1"},
		{"type/cycA", crossedCycleAt(3, 1)},
	}, found(t, doc, boundsCode), sortFindings(), cmp.AllowUnexported(finding{})), "bounds findings (-want +got)")
	assert.Empty(t, cmp.Diff([]finding{
		{"property/a/empty", "default lies outside the bounds declared for it"},
	}, found(t, doc, defaultCode), cmp.AllowUnexported(finding{})), "default findings (-want +got)")
}

// TestValidate_ComposedMapMemberCountsAreIntersected pins that when a Model
// composes a MapT directly or through an alias scalar, the MapT's
// MinProperties and MaxProperties participate in member-count intersection and
// pass/bounds-admit-no-value reporting, while a model composing an already
// crossed MapT leaves the MapT to report itself.
func TestValidate_ComposedMapMemberCountsAreIntersected(t *testing.T) {
	t.Parallel()
	one, two, three := new(int64(1)), new(int64(2)), new(int64(3))
	doc := modelOf(
		property("property/a/empty", ir.TypeRef{Target: "type/overMap"}, defaulted(&ir.Value{Kind: ir.ValueObject})),
	)
	for _, typeDef := range []ir.TypeDef{
		&ir.MapT{ID: "type/minMap", Value: stringT, Constraints: &ir.Constraints{MinProperties: three}, Provenance: provAt("type/minMap")},
		&ir.MapT{ID: "type/crossedMap", Value: stringT, Constraints: &ir.Constraints{MinProperties: three, MaxProperties: one}, Provenance: provAt("type/crossedMap")},
		&ir.Scalar{ID: "type/aliasToMinMap", Base: &ir.TypeRef{Target: "type/minMap"}, Provenance: provAt("type/aliasToMinMap")},
		countedModel("type/overMap", "type/minMap", nil, two),
		countedModel("type/overAliasedMap", "type/aliasToMinMap", nil, one),
		countedModel("type/overCrossedMap", "type/crossedMap", nil, nil),
	} {
		doc.Types[typeDef.Common().ID] = typeDef
	}

	assert.Empty(t, cmp.Diff([]finding{
		{"type/crossedMap", "bounds admit no object: none has at least 3 members and at most 1"},
		{"type/overMap", "bounds admit no object: none has at least 3 members and at most 2"},
		{"type/overAliasedMap", "bounds admit no object: none has at least 3 members and at most 1"},
	}, found(t, doc, boundsCode), sortFindings(), cmp.AllowUnexported(finding{})), "bounds findings (-want +got)")
	assert.Empty(t, cmp.Diff([]finding{
		{"property/a/empty", "default lies outside the bounds declared for it"},
	}, found(t, doc, defaultCode), cmp.AllowUnexported(finding{})), "default findings (-want +got)")
}

// countedChains are the compositions TestValidate_MemberCountsCostLinearWork
// validates at a size: n models, each writing a minimum of its place in the
// chain, composed in a chain of bases and in a chain of mixins each named
// through an alias, the last model's maximum of 0 crossing the minimum its
// composition brings.
func countedChains() map[string]func(n int) *ir.Document {
	model := func(i int) ir.TypeID { return ir.TypeID(fmt.Sprintf("type/m%05d", i)) }
	build := func(count int, compose func(composer *ir.Model, i int, types ir.TypeRegistry)) *ir.Document {
		types := ir.TypeRegistry{}
		for i := range count {
			composer := countedModel(model(i), "", new(int64(i)), nil)
			if i == count-1 {
				composer.Constraints.MaxProperties = new(int64(0))
			}
			if i > 0 {
				compose(composer, i, types)
			}
			types[composer.ID] = composer
		}
		return &ir.Document{IRVersion: ir.IRVersion, Name: "t", Version: "1", Types: types}
	}
	return map[string]func(n int) *ir.Document{
		"a chain of bases": func(count int) *ir.Document {
			return build(count, func(composer *ir.Model, i int, _ ir.TypeRegistry) {
				composer.Base = &ir.TypeRef{Target: model(i - 1)}
			})
		},
		"a chain of mixins through aliases": func(count int) *ir.Document {
			return build(count, func(composer *ir.Model, i int, types ir.TypeRegistry) {
				alias := ir.TypeID(fmt.Sprintf("type/a%05d", i))
				types[alias] = &ir.Scalar{ID: alias, Base: &ir.TypeRef{Target: model(i - 1)}, Provenance: provAt(string(alias))}
				composer.Mixins = []ir.TypeRef{{Target: alias}}
			})
		},
	}
}

// TestValidate_MemberCountsCostLinearWork holds validating each countedChains
// composition to one finding, at its last model, whose crossed counts reach
// back to the chain's start, and its allocations and bytes to linear growth
// around 125, 250 and 500 models, as
// TestValidate_DiscriminatorRoutesCostLinearWork does: reading each model's
// composition of its own grows with the square of the chain. It does not run
// in parallel, since both counts are process-wide.
func TestValidate_MemberCountsCostLinearWork(t *testing.T) {
	sizes := [3]int{125, 250, 500}
	for name, build := range countedChains() {
		var allocs, bytes [3]float64
		for k, n := range sizes {
			allocs[k], bytes[k] = costAround(t, n, build, func(t *testing.T, size int, diags []ir.Diagnostic) {
				counts := withCode(diags, boundsCode)
				require.Len(t, counts, 1, "%s of %d: one finding", name, size)
				require.Equal(t, fmt.Sprintf("bounds admit no object: none has at least %d members and at most 0", size-1),
					counts[0].Message, "%s of %d: the last model's counts reach the chain's start", name, size)
			})
		}
		costtest.AssertMarginalGrowth(t, sizes, allocs, name+": allocations")
		costtest.AssertMarginalGrowth(t, sizes, bytes, name+": bytes")
	}
}

// cycleModel is a model at pointer in source, composing base where it is set,
// of the member counts minimum and maximum, nil leaving one unset.
func cycleModel(id ir.TypeID, source int, pointer jsontext.Pointer, base ir.TypeID, minimum, maximum *int64) *ir.Model {
	model := countedModel(id, base, minimum, maximum)
	model.Provenance = ir.Provenance{Source: source, Pointer: pointer}
	return model
}

// crossedCycles is what pass.Validate reports of doc as
// pass/bounds-admit-no-value, by the node each finding names, each held to be
// a warning carrying that node's provenance.
func crossedCycles(t *testing.T, doc *ir.Document) map[string]string {
	t.Helper()
	got := map[string]string{}
	for _, diagnostic := range withCode(validated(t, doc), boundsCode) {
		assert.Equal(t, ir.SeverityWarning, diagnostic.Severity, diagnostic.Message)
		want := doc.Types[ir.TypeID(diagnostic.Provenance.Node)].Common().Provenance
		want.Node = diagnostic.Provenance.Node
		assert.Equal(t, want, diagnostic.Provenance, "a finding carries its model's provenance: %s", diagnostic.Message)
		got[diagnostic.Provenance.Node] = diagnostic.Message
	}
	return got
}

// crossedCycleAt is the finding on a cycle whose intersected member counts
// are at least minimum and at most maximum.
func crossedCycleAt(minimum, maximum int) string {
	return fmt.Sprintf("composes itself, alone or through other models, and the intersected member counts of that "+
		"cycle admit no object: none has at least %d members and at most %d", minimum, maximum)
}

// TestValidate_ACrossedCompositionCycleIsToldOnceAtItsLeastMember pins the
// one report of a cycle of models composing one another whose intersected
// member counts admit no object: at the member whose provenance is least,
// whatever its ID, for a cycle of two, a model composing itself and one doing
// so through an alias; none for a cycle admitting an object, one whose
// minimum equals its maximum among them, one writing no count, or a model
// composing a crossed cycle; and a cycle composing a crossed model outside it
// is left to that model, which tells its own.
func TestValidate_ACrossedCompositionCycleIsToldOnceAtItsLeastMember(t *testing.T) {
	t.Parallel()
	one, two, three := new(int64(1)), new(int64(2)), new(int64(3))
	doc := &ir.Document{IRVersion: ir.IRVersion, Name: "t", Version: "1", Types: ir.TypeRegistry{}}
	composesCrossed := cycleModel("type/x/p", 0, "/components/schemas/P", "type/x/q", nil, nil)
	composesCrossed.Mixins = []ir.TypeRef{{Target: "type/x/crossed"}}
	for _, typeDef := range []ir.TypeDef{
		cycleModel("type/x/a", 0, "/components/schemas/Z", "type/x/b", three, nil),
		cycleModel("type/x/b", 0, "/components/schemas/Y", "type/x/a", nil, one),
		cycleModel("type/x/self", 0, "/components/schemas/Self", "type/x/self", three, one),
		cycleModel("type/x/via", 0, "/components/schemas/Via", "type/x/alias", three, one),
		&ir.Scalar{ID: "type/x/alias", Base: &ir.TypeRef{Target: "type/x/via"}, Provenance: ir.Provenance{Pointer: "/components/schemas/Alias"}},
		cycleModel("type/x/c", 0, "/components/schemas/C", "type/x/d", one, three),
		cycleModel("type/x/d", 0, "/components/schemas/D", "type/x/c", nil, nil),
		cycleModel("type/x/g", 0, "/components/schemas/G", "type/x/h", two, nil),
		cycleModel("type/x/h", 0, "/components/schemas/H", "type/x/g", nil, two),
		cycleModel("type/x/e", 0, "/components/schemas/E", "type/x/f", nil, nil),
		cycleModel("type/x/f", 0, "/components/schemas/F", "type/x/e", nil, nil),
		cycleModel("type/x/outside", 0, "/components/schemas/Outside", "type/x/self", nil, nil),
		composesCrossed,
		cycleModel("type/x/q", 0, "/components/schemas/Q", "type/x/p", nil, nil),
		cycleModel("type/x/crossed", 0, "/components/schemas/Crossed", "", three, one),
	} {
		doc.Types[typeDef.Common().ID] = typeDef
	}

	assert.Equal(t, map[string]string{
		"type/x/b":       crossedCycleAt(3, 1),
		"type/x/self":    crossedCycleAt(3, 1),
		"type/x/via":     crossedCycleAt(3, 1),
		"type/x/crossed": "bounds admit no object: none has at least 3 members and at most 1",
	}, crossedCycles(t, doc))
}

// TestValidate_ACrossedCycleIsToldAtOneMemberInEitherDirection pins the site
// and the message of a crossed cycle of three models to the cycle and not to
// how it is written: composed one way round or the other, it is told at the
// model of least Source, though its pointer is the greatest, and between two
// of one provenance, at the least ID.
func TestValidate_ACrossedCycleIsToldAtOneMemberInEitherDirection(t *testing.T) {
	t.Parallel()
	two, four := new(int64(2)), new(int64(4))
	for _, tc := range []struct {
		name  string
		bases map[ir.TypeID]ir.TypeID
	}{
		{"k, l, m", map[ir.TypeID]ir.TypeID{"type/x/k": "type/x/l", "type/x/l": "type/x/m", "type/x/m": "type/x/k"}},
		{"k, m, l", map[ir.TypeID]ir.TypeID{"type/x/k": "type/x/m", "type/x/m": "type/x/l", "type/x/l": "type/x/k"}},
	} {
		doc := &ir.Document{IRVersion: ir.IRVersion, Name: "t", Version: "1", Types: ir.TypeRegistry{
			"type/x/k": cycleModel("type/x/k", 1, "/components/schemas/A", tc.bases["type/x/k"], four, nil),
			"type/x/l": cycleModel("type/x/l", 0, "/components/schemas/Z", tc.bases["type/x/l"], nil, two),
			"type/x/m": cycleModel("type/x/m", 0, "/components/schemas/Z", tc.bases["type/x/m"], nil, nil),
		}}
		assert.Equal(t, map[string]string{"type/x/l": crossedCycleAt(4, 2)}, crossedCycles(t, doc), "%s", tc.name)
	}
}

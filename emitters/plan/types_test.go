// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan_test

import (
	"fmt"
	"math"
	"runtime"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/internal/decls"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// TestBuild_FlattensAModelAcrossItsComposition holds each field read off the
// flattening to one model that composes a base, a mixin and a list, requires a
// deprecated mixed-in member and an undeclared name, and redeclares two
// members of its base, stating none of what the base says of them: one
// required and deprecated there, one secret; plus an empty model whose
// Flattened stays nil.
func TestBuild_FlattensAModelAcrossItsComposition(t *testing.T) {
	t.Parallel()
	useUID := &ir.Deprecation{Message: "use uid"}
	useSummary := &ir.Deprecation{Message: "use summary"}
	base := irtest.ModelOf("type/base", func(model *ir.Model) {
		model.Properties = []ir.Property{
			property(model.ID, "id", func(member *ir.Property) { member.Required, member.Deprecation = true, useUID }),
			property(model.ID, "token", func(member *ir.Property) { member.Secret = true }),
		}
	})
	mixin := irtest.ModelOf("type/mixin", func(model *ir.Model) {
		model.Properties = []ir.Property{
			property(model.ID, "note", func(member *ir.Property) { member.Deprecation = useSummary }),
		}
	})
	widget := irtest.ModelOf("type/widget", func(model *ir.Model) {
		model.Base = &ir.TypeRef{Target: base.ID}
		model.Mixins = irtest.RefsTo(mixin.ID, "type/tags")
		model.Properties = []ir.Property{
			property(model.ID, "name", func(member *ir.Property) { member.Required = true }),
			property(model.ID, "id", nil),
			property(model.ID, "token", nil),
		}
		model.Requires = []string{"note", "extra"}
	})
	empty := irtest.ModelOf("type/empty", nil)
	tags := &ir.List{ID: "type/tags", ElementType: ir.TypeRef{Target: "type/string"}}
	doc := irtest.DocOf(base, mixin, widget, empty, tags, &ir.Primitive{
		ID: "type/string", PrimitiveKind: ir.PrimitiveString,
	})

	built := build(t, doc, plan.Policy{})

	want := plan.TypePlan{
		Flattened:   []ir.PropertyID{"type/widget/id", "type/widget/token", "type/mixin/note", "type/widget/name"},
		Required:    []ir.PropertyID{"type/widget/id", "type/mixin/note", "type/widget/name"},
		Undeclared:  []string{"extra"},
		Redacted:    []ir.PropertyID{"type/widget/token"},
		Deprecated:  map[ir.PropertyID]*ir.Deprecation{"type/widget/id": useUID, "type/mixin/note": useSummary},
		Unflattened: []ir.TypeID{"type/tags"},
	}
	assert.Empty(t, cmp.Diff(want, built.Types[widget.ID]), "(-want +got)")
	assert.Same(t, useUID, built.Types[widget.ID].Deprecated["type/widget/id"],
		"the plan points into the document and copies none of it")
	assert.Same(t, useSummary, built.Types[widget.ID].Deprecated["type/mixin/note"],
		"the plan points into the document and copies none of it")
	assert.Empty(t, cmp.Diff(plan.TypePlan{
		Flattened:  []ir.PropertyID{"type/mixin/note"},
		Deprecated: map[ir.PropertyID]*ir.Deprecation{"type/mixin/note": useSummary},
	}, built.Types[mixin.ID]), "(-want +got)")
	assert.Empty(t, cmp.Diff(plan.TypePlan{}, built.Types[empty.ID]),
		"an empty model leaves Flattened nil (-want +got)")
	assert.Empty(t, cmp.Diff(plan.TypePlan{}, built.Types[tags.ID]), "a list composes no member (-want +got)")
}

// TestBuild_ClassifiesAUnionsWireShape holds each union's wire shape and
// TypePlan.Strict under Policy.StrictExclusive: enabling it sets Strict and
// marks it in TypePlan.Inferred at the union's provenance with the plan's
// heuristic in place of any the union carried, and turning it off removes both
// Strict and the mark (docs/emitters/plan/policy.md).
func TestBuild_ClassifiesAUnionsWireShape(t *testing.T) {
	t.Parallel()
	require.True(t, ir.Inferred("strict-exclusive").IsCanonical())
	discriminator := &ir.Discriminator{PropertyName: "kind"}
	provenance := ir.Provenance{
		Source:    1,
		Pointer:   "/components/schemas/Union",
		Position:  ir.Position{Line: 7, Column: 3},
		WrittenBy: 2,
		Node:      "type/union",
		Inferred:  "compiler-heuristic",
	}
	marked := provenance
	marked.Inferred = "strict-exclusive"
	tests := []struct {
		name       string
		union      ir.Union
		want       plan.UnionShape
		wantStrict bool
	}{
		{"exactly one variant holds a value", ir.Union{Exclusive: true}, plan.UnionOneOf, true},
		{"one or more variants hold a value", ir.Union{}, plan.UnionAnyOf, false},
		{"a tag the discriminator locates", ir.Union{WireTagged: true, Discriminator: discriminator},
			plan.UnionDiscriminated, false},
		{"a tag on an exclusive union", ir.Union{WireTagged: true, Exclusive: true, Discriminator: discriminator},
			plan.UnionDiscriminated, false},
		{"the one key of an object", ir.Union{WireTagged: true}, plan.UnionKeyTagged, false},
		{"an exclusive union tagged by its key", ir.Union{WireTagged: true, Exclusive: true}, plan.UnionKeyTagged, false},
		{"a discriminator on a payload naming no variant", ir.Union{Discriminator: discriminator}, plan.UnionAnyOf, false},
		{"a discriminator on an exclusive payload naming no variant",
			ir.Union{Exclusive: true, Discriminator: discriminator}, plan.UnionOneOf, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			union := tc.union
			union.ID = "type/union"
			union.Provenance = provenance
			doc := irtest.DocOf(&union)

			lenient := build(t, doc, plan.Policy{}).Types[union.ID]
			assert.Empty(t, cmp.Diff(plan.TypePlan{Union: tc.want}, lenient),
				"with StrictExclusive off no union is strict or marked inferred (-want +got)")

			wantStrictPlan := plan.TypePlan{Union: tc.want, Strict: tc.wantStrict}
			if tc.wantStrict {
				wantStrictPlan.Inferred = map[string]ir.Provenance{"Strict": marked}
			}
			strict := build(t, doc, plan.Policy{StrictExclusive: true}).Types[union.ID]
			assert.Empty(t, cmp.Diff(wantStrictPlan, strict), "(-want +got)")
		})
	}
}

// TestBuild_EveryKindHasAPlan is the dispatch's switch-completeness test
// (T-1): derives says what Build reads off each kind, and a kind ir declares
// that it does not list fails here until the dispatch and this table say what
// the plan derives of it.
func TestBuild_EveryKindHasAPlan(t *testing.T) {
	t.Parallel()
	derives := map[ir.TypeKind]plan.TypePlan{
		ir.KindPrimitive: {},
		ir.KindScalar:    {},
		ir.KindModel:     {Flattened: []ir.PropertyID{"type/model/id"}},
		ir.KindUnion:     {Union: plan.UnionAnyOf},
		ir.KindEnum:      {},
		ir.KindList:      {},
		ir.KindMap:       {},
		ir.KindTuple:     {},
		ir.KindLiteral:   {},
		ir.KindExternal:  {},
		ir.KindAny:       {},
	}
	pkg, err := decls.Load("github.com/dexpace/morphic/ir")
	require.NoError(t, err)
	kinds, err := pkg.StringConsts("TypeKind")
	require.NoError(t, err)
	require.Len(t, kinds, len(derives), "derives lists a kind ir does not declare, or misses one it does")

	for _, declared := range kinds {
		typeKind := ir.TypeKind(declared.Value)
		t.Run(declared.Value, func(t *testing.T) {
			t.Parallel()
			want, listed := derives[typeKind]
			require.True(t, listed, "derives does not say what the plan reads off a %s", typeKind)
			typeDef, ok := ir.NewTypeDef(typeKind)
			require.True(t, ok)
			typeDef.Common().ID = ir.TypeID("type/" + declared.Value)
			if model, isModel := typeDef.(*ir.Model); isModel {
				model.Properties = []ir.Property{property(model.ID, "id", nil)}
			}

			built := build(t, irtest.DocOf(typeDef), plan.Policy{})

			got, planned := built.Types[typeDef.Common().ID]
			require.True(t, planned, "every registry type has an entry")
			assert.Empty(t, cmp.Diff(want, got), "(-want +got)")
		})
	}
}

func TestBuild_ANilEntryPlansAsTheZeroTypePlan(t *testing.T) {
	t.Parallel()
	doc := &ir.Document{Types: ir.TypeRegistry{
		"type/untyped": nil,
		"type/model":   (*ir.Model)(nil),
		"type/union":   (*ir.Union)(nil),
		"type/scalar":  (*ir.Scalar)(nil),
	}}

	built := build(t, doc, plan.Policy{StrictExclusive: true})

	want := map[ir.TypeID]plan.TypePlan{"type/untyped": {}, "type/model": {}, "type/union": {}, "type/scalar": {}}
	assert.Empty(t, cmp.Diff(want, built.Types), "(-want +got)")
}

// TestBuild_ReadsSensitiveAlongTheBaseChain holds Build's TypePlan.Sensitive to
// ir.SensitivityReader across direct, chained, non-Base and cyclic shapes, and
// confirms a member of a sensitive type is redacted without marking the model
// holding it sensitive.
func TestBuild_ReadsSensitiveAlongTheBaseChain(t *testing.T) {
	t.Parallel()
	secret := irtest.ScalarOf("type/secret", "type/string")
	secret.Sensitive = true
	list := &ir.List{ID: "type/list", Sensitive: true, ElementType: ir.TypeRef{Target: "type/string"}}
	doc := irtest.DocOf(
		&ir.Primitive{ID: "type/string", PrimitiveKind: ir.PrimitiveString},
		secret,
		list,
		irtest.ScalarOf("type/over-secret", secret.ID),
		irtest.ScalarOf("type/twice-over-secret", "type/over-secret"),
		irtest.ModelOf("type/over-sensitive-list", func(model *ir.Model) { model.Base = &ir.TypeRef{Target: list.ID} }),
		irtest.ScalarOf("type/plain", "type/string"),
		irtest.ScalarOf("type/opaque", ""),
		irtest.ScalarOf("type/dangling", "type/missing"),
		irtest.ScalarOf("type/loop-a", "type/loop-b"),
		irtest.ScalarOf("type/loop-b", "type/loop-a"),
		irtest.ModelOf("type/mixes-sensitive-list", func(model *ir.Model) { model.Mixins = irtest.RefsTo(list.ID) }),
		irtest.ModelOf("type/implements-secret", func(model *ir.Model) { model.Implements = irtest.RefsTo(secret.ID) }),
		irtest.ModelOf("type/holds-secret", func(model *ir.Model) {
			model.Properties = []ir.Property{property(model.ID, "key", func(member *ir.Property) { member.Type.Target = secret.ID })}
		}),
	)

	built := build(t, doc, plan.Policy{})

	want := map[ir.TypeID]bool{
		"type/string":               false,
		"type/secret":               true,
		"type/list":                 true,
		"type/over-secret":          true,
		"type/twice-over-secret":    true,
		"type/over-sensitive-list":  true,
		"type/plain":                false,
		"type/opaque":               false,
		"type/dangling":             false,
		"type/loop-a":               false,
		"type/loop-b":               false,
		"type/mixes-sensitive-list": false,
		"type/implements-secret":    false,
		"type/holds-secret":         false,
	}
	got := map[ir.TypeID]bool{}
	for id, typePlan := range built.Types {
		got[id] = typePlan.Sensitive
	}
	assert.Empty(t, cmp.Diff(want, got), "(-want +got)")
	assert.Equal(t, []ir.PropertyID{"type/holds-secret/key"}, built.Types["type/holds-secret"].Redacted,
		"a member of a sensitive type is redacted, and the model holding it is not sensitive for that")
}

// decorator builds the anonymous scalar id over base, which says nothing its
// base does not.
func decorator(id, base ir.TypeID) *ir.Scalar {
	scalar := irtest.ScalarOf(id, base)
	scalar.Anonymous = true
	scalar.Docs.Description = "a note beside the reference"
	return scalar
}

// TestBuild_ResolvesADecoratorToItsChainsEnd plans, in one registry, a
// decorator of every way a chain ends, and the types that are none.
func TestBuild_ResolvesADecoratorToItsChainsEnd(t *testing.T) {
	t.Parallel()
	modelDecorator := irtest.ModelOf("type/model-decorator", func(model *ir.Model) {
		model.Anonymous = true
		model.Base = &ir.TypeRef{Target: "type/status"}
	})
	named := irtest.ScalarOf("type/named-alias", "type/status")
	doc := irtest.DocOf(
		&ir.Enum{ID: "type/status", ValueType: ir.PrimitiveString, Closed: true},
		decorator("type/once", "type/status"),
		decorator("type/twice", "type/once"),
		decorator("type/thrice", "type/twice"),
		modelDecorator,
		named,
		decorator("type/over-named", named.ID),
		decorator("type/dangling", "type/missing"),
		decorator("type/over-typed-nil", "type/typed-nil"),
		decorator("type/self", "type/self"),
		decorator("type/loop-a", "type/loop-b"),
		decorator("type/loop-b", "type/loop-a"),
		decorator("type/into-loop", "type/loop-a"),
	)
	doc.Types["type/typed-nil"] = (*ir.Scalar)(nil)

	built := build(t, doc, plan.Policy{})

	want := map[ir.TypeID]ir.TypeID{
		"type/status":          "",
		"type/once":            "type/status",
		"type/twice":           "type/status",
		"type/thrice":          "type/status",
		"type/model-decorator": "type/status",
		"type/named-alias":     "",
		"type/over-named":      "type/named-alias",
		"type/dangling":        "",
		"type/over-typed-nil":  "",
		"type/typed-nil":       "",
		"type/self":            "",
		"type/loop-a":          "",
		"type/loop-b":          "",
		"type/into-loop":       "",
	}
	got := map[ir.TypeID]ir.TypeID{}
	for id, typePlan := range built.Types {
		got[id] = typePlan.Alias
	}
	assert.Empty(t, cmp.Diff(want, got), "(-want +got)")
}

// buildBytes returns the fewest bytes plan.Build allocates across three runs
// after one warm-up call.
func buildBytes(t *testing.T, doc *ir.Document) float64 {
	t.Helper()

	_, diagnostics := plan.Build(doc, nil, plan.Policy{})
	require.Empty(t, diagnostics)

	minBytes := math.Inf(1)
	for range 3 {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, diagnostics = plan.Build(doc, nil, plan.Policy{})
		runtime.ReadMemStats(&after)
		require.Empty(t, diagnostics)
		minBytes = min(minBytes, float64(after.TotalAlloc-before.TotalAlloc))
	}
	return minBytes
}

// buildBytesAround averages buildBytes across four sizes spread evenly across
// one doubling from baseSize so map and slice doubling steps cancel out.
func buildBytesAround(t *testing.T, baseSize int, makeDoc func(size int) *ir.Document,
	check func(t *testing.T, size int, built *plan.Plan),
) float64 {
	t.Helper()
	const spread = 4
	var total float64
	for step := range spread {
		size := int(math.Round(float64(baseSize) * math.Exp2(float64(step)/spread)))
		doc := makeDoc(size)
		check(t, size, build(t, doc, plan.Policy{}))
		total += buildBytes(t, doc) / spread
	}
	return total
}

// TestBuild_SharedChainsCostLinearBytes holds plan.Build to linear byte growth
// across three shared-chain shapes — sensitivity, alias-flattening and
// decorator — pinning that typePlans reuses its shared readers across types.
// It does not run in parallel because MemStats is process-wide.
func TestBuild_SharedChainsCostLinearBytes(t *testing.T) {
	prevProcs := runtime.GOMAXPROCS(1)
	t.Cleanup(func() { runtime.GOMAXPROCS(prevProcs) })
	chainID := func(prefix string, index int) ir.TypeID {
		return ir.TypeID(fmt.Sprintf("type/%s%04d", prefix, index))
	}
	shapes := []struct {
		name    string
		makeDoc func(size int) *ir.Document
		check   func(t *testing.T, size int, built *plan.Plan)
	}{
		{
			name: "sensitivity chain",
			makeDoc: func(size int) *ir.Document {
				secret := irtest.ScalarOf("type/secret", "")
				secret.Sensitive = true
				doc := irtest.DocOf(secret)
				for index := range size {
					next := ir.TypeID("type/secret")
					if index+1 < size {
						next = chainID("s", index+1)
					}
					doc.Types[chainID("s", index)] = irtest.ScalarOf(chainID("s", index), next)
				}
				return doc
			},
			check: func(t *testing.T, size int, built *plan.Plan) {
				t.Helper()
				require.Len(t, built.Types, size+1)
				require.True(t, built.Types[chainID("s", 0)].Sensitive)
			},
		},
		{
			name: "alias chain across models",
			makeDoc: func(size int) *ir.Document {
				base := irtest.ModelOf("type/base", func(model *ir.Model) {
					model.Properties = []ir.Property{property(model.ID, "id", nil)}
				})
				doc := irtest.DocOf(base)
				for index := range size {
					next := base.ID
					if index+1 < size {
						next = chainID("a", index+1)
					}
					doc.Types[chainID("a", index)] = irtest.ScalarOf(chainID("a", index), next)
				}
				head := chainID("a", 0)
				for index := range size {
					modelID := chainID("m", index)
					doc.Types[modelID] = irtest.ModelOf(modelID, func(model *ir.Model) {
						model.Base = &ir.TypeRef{Target: head}
					})
				}
				return doc
			},
			check: func(t *testing.T, size int, built *plan.Plan) {
				t.Helper()
				require.Len(t, built.Types, 2*size+1)
				require.Equal(t, []ir.PropertyID{"type/base/id"}, built.Types[chainID("m", 0)].Flattened)
			},
		},
		{
			name: "decorator chain",
			makeDoc: func(size int) *ir.Document {
				doc := irtest.DocOf(&ir.Primitive{ID: "type/string", PrimitiveKind: ir.PrimitiveString})
				for index := range size {
					next := ir.TypeID("type/string")
					if index+1 < size {
						next = chainID("d", index+1)
					}
					doc.Types[chainID("d", index)] = decorator(chainID("d", index), next)
				}
				return doc
			},
			check: func(t *testing.T, size int, built *plan.Plan) {
				t.Helper()
				require.Len(t, built.Types, size+1)
				require.Equal(t, ir.TypeID("type/string"), built.Types[chainID("d", 0)].Alias)
			},
		},
	}

	for _, shape := range shapes {
		t.Run(shape.name, func(t *testing.T) {
			var bytes [3]float64
			for index, baseSize := range []int{64, 128, 256} {
				bytes[index] = buildBytesAround(t, baseSize, shape.makeDoc, shape.check)
			}
			assert.Positive(t, bytes[1]-bytes[0], "bytes grow with registry size: %v", bytes)
			assert.LessOrEqual(t, bytes[2]-bytes[1], 2.5*(bytes[1]-bytes[0]),
				"bytes around 64, 128, 256 grow linearly: %v", bytes)
		})
	}
}

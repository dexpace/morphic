// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass_test

import (
	"fmt"
	"math"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/pass"
)

// chainedDiscriminators is the document of GitHub #850: n+1 models chained by
// Base, and n bases, each routing a discriminator mapping to the bottom of the
// chain. Validate asks, for every base, whether that model is its subtype, and
// the answer is no.
func chainedDiscriminators(count int) *ir.Document {
	chain := func(i int) ir.TypeID { return ir.TypeID(fmt.Sprintf("type/c%05d", i)) }
	types := ir.TypeRegistry{chain(0): &ir.Model{ID: chain(0)}}
	for i := 1; i <= count; i++ {
		types[chain(i)] = &ir.Model{ID: chain(i), Base: &ir.TypeRef{Target: chain(i - 1)}}
	}
	for k := range count {
		id := ir.TypeID(fmt.Sprintf("type/m%05d", k))
		types[id] = &ir.Model{ID: id, Discriminator: &ir.Discriminator{
			Mapping: map[string]ir.TypeID{"x": chain(count)},
		}}
	}
	return &ir.Document{IRVersion: ir.IRVersion, Name: "t", Version: "1", Types: types}
}

// spread is how many sizes costAround averages over across one doubling.
const spread = 8

// costAround returns the allocations and bytes one Validate of build's document
// makes, averaged over spread sizes spread evenly across the doubling from n,
// after holding each document to holds.
//
// Maps double and slices grow by about a quarter as they fill, so the bytes one
// size allocates step up wherever a table or a backing array happens to grow.
// Averaged across a whole doubling the steps cancel, rather than one falling
// between two of the sizes a test compares and reading as superlinear growth.
func costAround(t *testing.T, count int, build func(n int) *ir.Document,
	holds func(t *testing.T, size int, diags []ir.Diagnostic),
) (allocs, bytes float64) {
	t.Helper()
	for j := range spread {
		size := int(math.Round(float64(count) * math.Exp2(float64(j)/spread)))
		doc := build(size)
		holds(t, size, validatedOnce(t, doc))
		a, b := validateCost(t, doc)
		allocs += a / spread
		bytes += b / spread
	}
	return allocs, bytes
}

// TestValidate_DiscriminatorRoutesCostLinearWork holds the work of validating
// #850's document to linear growth, counted in allocations and in bytes rather
// than timed, around three sizes (see costAround): the growth of each from 2n
// to 4n is at most 2.5 times its growth from n to 2n, so fixed costs cancel,
// linear work gives 2 and a walk of the chain per route 4. Bytes catch a walk
// that reuses its buffers, which allocates few times for much work. It does not
// run in parallel, since both counts are process-wide.
func TestValidate_DiscriminatorRoutesCostLinearWork(t *testing.T) {
	var allocs, bytes [3]float64
	for k, n := range []int{250, 500, 1000} {
		allocs[k], bytes[k] = costAround(t, n, chainedDiscriminators, func(t *testing.T, size int, diags []ir.Diagnostic) {
			var rejected int
			for _, diagnostic := range diags {
				if diagnostic.Code == "pass/discriminator-missing-variant" {
					rejected++
				}
			}
			require.Equal(t, size, rejected, "every base's route must reach the subtype question, or the count compares nothing")
		})
	}
	assert.LessOrEqual(t, allocs[2]-allocs[1], 2.5*(allocs[1]-allocs[0]),
		"allocations around 250, 500, 1000: %v", allocs)
	assert.LessOrEqual(t, bytes[2]-bytes[1], 2.5*(bytes[1]-bytes[0]),
		"bytes around 250, 500, 1000: %v", bytes)
}

// chainedHolders is n+1 models chained by Base, each holding a discriminator
// that routes nothing, so each of the n below the top is a subtype no route
// reaches, below as many discriminators as there are models above it.
func chainedHolders(count int) *ir.Document {
	chain := func(i int) ir.TypeID { return ir.TypeID(fmt.Sprintf("type/c%05d", i)) }
	types := ir.TypeRegistry{}
	for i := 0; i <= count; i++ {
		model := &ir.Model{ID: chain(i), Discriminator: &ir.Discriminator{PropertyName: "kind"}}
		if i > 0 {
			model.Base = &ir.TypeRef{Target: chain(i - 1)}
		}
		types[model.ID] = model
	}
	return &ir.Document{IRVersion: ir.IRVersion, Name: "t", Version: "1", Types: types}
}

// TestValidate_UnroutedSubtypesCostLinearWork holds validating chainedHolders
// to one finding a subtype, at the discriminator nearest above it, and its
// allocations and bytes to linear growth around three sizes, as
// TestValidate_DiscriminatorRoutesCostLinearWork does: a finding a pair of
// discriminator and subtype below it grows with the square of the chain, and
// so does a walk below each discriminator. It does not run in parallel, since
// both counts are process-wide.
func TestValidate_UnroutedSubtypesCostLinearWork(t *testing.T) {
	var allocs, bytes [3]float64
	for k, n := range []int{250, 500, 1000} {
		allocs[k], bytes[k] = costAround(t, n, chainedHolders, func(t *testing.T, size int, diags []ir.Diagnostic) {
			require.Len(t, withCode(diags, "pass/discriminator-unrouted-variant"), size, "one finding a subtype")
		})
	}
	assert.LessOrEqual(t, allocs[2]-allocs[1], 2.5*(allocs[1]-allocs[0]),
		"allocations around 250, 500, 1000: %v", allocs)
	assert.LessOrEqual(t, bytes[2]-bytes[1], 2.5*(bytes[1]-bytes[0]),
		"bytes around 250, 500, 1000: %v", bytes)
}

// chainedProperties is n+1 models chained by Base, the top declaring property
// "property/kind".
func chainedProperties(count int) (ir.TypeRegistry, ir.TypeID) {
	chain := func(i int) ir.TypeID { return ir.TypeID(fmt.Sprintf("type/c%05d", i)) }
	types := ir.TypeRegistry{"type/string": &ir.Primitive{ID: "type/string", PrimitiveKind: ir.PrimitiveString}}
	for i := 0; i <= count; i++ {
		model := &ir.Model{ID: chain(i)}
		if i == 0 {
			model.Properties = []ir.Property{{ID: "property/kind", Type: ir.TypeRef{Target: "type/string"}}}
		} else {
			model.Base = &ir.TypeRef{Target: chain(i - 1)}
		}
		types[model.ID] = model
	}
	return types, chain(count)
}

// exposureShapes are the documents whose exposed-property questions Validate
// asks once per site: a discriminator below each model of a chain, each
// tagging the property the chain's top declares, and n operations each
// sending the chain's bottom as multipart with that property encoded as a
// part. Every question is answered yes. A discriminator sits on a model with
// no subtype, so none has a subtype it leaves unrouted
// (TestValidate_UnroutedSubtypesCostLinearWork holds those).
func exposureShapes() map[string]func(n int) *ir.Document {
	return map[string]func(n int) *ir.Document{
		"discriminators below a chain tagging its top's property": func(count int) *ir.Document {
			types, _ := chainedProperties(count)
			for i := 0; i <= count; i++ {
				id := ir.TypeID(fmt.Sprintf("type/d%05d", i))
				types[id] = &ir.Model{ID: id, Base: &ir.TypeRef{Target: ir.TypeID(fmt.Sprintf("type/c%05d", i))},
					Discriminator: &ir.Discriminator{Property: "property/kind"}}
			}
			return &ir.Document{IRVersion: ir.IRVersion, Name: "t", Version: "1", Types: types}
		},
		"multipart parts naming the top's property of the bottom": func(count int) *ir.Document {
			types, bottom := chainedProperties(count)
			operations := make([]ir.Operation, count)
			for i := range operations {
				operations[i] = ir.Operation{ID: ir.OperationID(fmt.Sprintf("op%05d", i)), Request: &ir.Payload{Contents: []ir.Content{{
					MediaType: "multipart/form-data", Type: ir.TypeRef{Target: bottom},
					Encoding: map[ir.PropertyID]ir.PartEncoding{"property/kind": {}},
				}}}}
			}
			doc := &ir.Document{IRVersion: ir.IRVersion, Name: "t", Version: "1", Types: types}
			doc.Services = []ir.Service{{Groups: []ir.OperationGroup{{Operations: operations}}}}
			return doc
		},
	}
}

// validateCost returns the fewest allocations and bytes a Validate of doc made
// in three runs after one that warms it up, on one processor as
// testing.AllocsPerRun counts. The fewest, because under the race detector
// sync.Pool drops a share of what it is handed, so the fmt calls Validate makes
// allocate a random amount more than they must, and never less.
func validateCost(t *testing.T, doc *ir.Document) (allocs, bytes float64) {
	t.Helper()
	ctx := t.Context()
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	_, err := pass.Validate(ctx, doc)
	require.NoError(t, err)
	allocs, bytes = math.Inf(1), math.Inf(1)
	for range 3 {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, err := pass.Validate(ctx, doc)
		runtime.ReadMemStats(&after)
		require.NoError(t, err)
		allocs = min(allocs, float64(after.Mallocs-before.Mallocs))
		bytes = min(bytes, float64(after.TotalAlloc-before.TotalAlloc))
	}
	return allocs, bytes
}

// TestValidate_ExposedPropertiesCostLinearBytes holds the bytes validating each
// exposure shape allocates to linear growth around three sizes, as the test
// above does for routes. Bytes, not allocations: a walk per question
// collects into maps that grow by doubling, which allocates few times for
// work that grows with the chain. It does not run in parallel, since the count
// is process-wide.
func TestValidate_ExposedPropertiesCostLinearBytes(t *testing.T) {
	for name, build := range exposureShapes() {
		t.Run(name, func(t *testing.T) {
			var bytes [3]float64
			for k, n := range []int{250, 500, 1000} {
				_, bytes[k] = costAround(t, n, build, func(t *testing.T, _ int, diags []ir.Diagnostic) {
					for _, diagnostic := range diags {
						require.NotContains(t, []string{"pass/discriminator-unknown-property", "ir/encoding-key-unknown-property"}, diagnostic.Code,
							"every question must be answered yes, or the sizes compare different work")
					}
				})
			}
			assert.LessOrEqual(t, bytes[2]-bytes[1], 2.5*(bytes[1]-bytes[0]),
				"bytes around 250, 500, 1000: %v", bytes)
		})
	}
}

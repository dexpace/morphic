// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package refmodel

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
)

// TestBuild_ReportsAFailureAndHoldsNothing pins the ways building a landing
// fails: the decoder refusing the node or panicking on it, and a landing whose
// document holds nothing at its position, which no table reports. Each is
// reported with the position, and nothing is held there.
func TestBuild_ReportsAFailureAndHoldsNothing(t *testing.T) {
	t.Parallel()
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("openapi: 3.1.0\ninfo: {title: t, version: '1'}\npaths: {}\n"+
		"components:\n  schemas:\n    A: {$ref: '#/x-lib/S'}\nx-lib: {S: {}}\n"), &root))
	bd := NewBuilder(reftable.Build(t.Context(), &root, reftable.Config{Self: "spec.yaml"}))
	bd.decode = func(context.Context, *yaml.Node, *schemaRef) error { return errors.New("planted") }

	built := bd.Build(t.Context())
	require.Len(t, built, 1)
	require.Error(t, built[0].Err)
	assert.Equal(t, "planted", built[0].Err.Error())
	assert.Nil(t, built[0].Schema)
	assert.Nil(t, bd.Bindings().SchemaAt(reftable.DocumentPointer{Pointer: "/x-lib/S"}))

	gone := bd.build(t.Context(), reftable.RawSchemaTarget{At: reftable.DocumentPointer{Pointer: "/nowhere"}})
	require.Error(t, gone.Err)
	assert.ErrorIs(t, gone.Err, errNotFound)

	bd = NewBuilder(reftable.Build(t.Context(), &root, reftable.Config{Self: "spec.yaml"}))
	bd.decode = func(context.Context, *yaml.Node, *schemaRef) error { panic("planted") }
	built = bd.Build(t.Context())
	require.Len(t, built, 1)
	require.Error(t, built[0].Err, "a panic in the decoder is a failure to build, not one that escapes")
	assert.Equal(t, "the parser panicked: planted", built[0].Err.Error())
}

// TestBuild_StopsOnceTheContextIsDone pins Build's and Walk's context: Build
// asks before each landing and Walk before each item of a schema's walk, so a
// done context builds and records nothing, where a live one does both.
func TestBuild_StopsOnceTheContextIsDone(t *testing.T) {
	t.Parallel()
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("openapi: 3.1.0\ninfo: {title: t, version: '1'}\npaths: {}\n"+
		"components:\n  schemas:\n    A: {$ref: '#/x-lib/S'}\nx-lib: {S: {properties: {p: {}}}}\n"), &root))
	table := reftable.Build(t.Context(), &root, reftable.Config{Self: "spec.yaml"})
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()

	assert.Empty(t, NewBuilder(table).Build(cancelled))

	built := NewBuilder(table).Build(t.Context())
	require.NotEmpty(t, built)
	js, at := built[0].Schema, built[0].Landing.At
	require.NotNil(t, js)
	bd := NewBuilder(table)
	bd.Walk(cancelled, js, at)
	assert.Nil(t, bd.Bindings().SchemaAt(at), "nothing recorded under a done context")
	bd.Walk(t.Context(), js, at)
	assert.Same(t, js, bd.Bindings().SchemaAt(at))
}

// TestBuild_QuotesAPanicOnOneBoundedLine pins that a panic in the decoder
// reaches the error as diag.Catch quotes it, whatever it panicked with: its
// lines joined and its length bounded, since the load phase reports the error
// as a diagnostic, which is rendered one per line.
func TestBuild_QuotesAPanicOnOneBoundedLine(t *testing.T) {
	t.Parallel()
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("components: {schemas: {A: {$ref: '#/x-lib/S'}}}\nx-lib: {S: {}}\n"), &root))
	huge := strings.Repeat("the parser faulted here\n", 1<<10)
	bd := NewBuilder(reftable.Build(t.Context(), &root, reftable.Config{Self: "spec.yaml"}))
	bd.decode = func(context.Context, *yaml.Node, *schemaRef) error { panic(huge) }

	built := bd.Build(t.Context())

	require.Len(t, built, 1)
	require.Error(t, built[0].Err)
	assert.Equal(t, "the parser panicked: "+diag.OneLine(errors.New(huge)), built[0].Err.Error())
	assert.NotContains(t, built[0].Err.Error(), "\n")
	assert.Less(t, len(built[0].Err.Error()), len(huge)/4, "the bound cut the value")
}

// chainOf returns a schema writing an array whose items nest depth arrays
// deep, the innermost writing a list of items, as a draft spells a tuple.
func chainOf(depth int) string {
	return strings.Repeat("{type: array, items: ", depth) + "[{}]" + strings.Repeat("}", depth)
}

// decodedAt decodes src as the parser decodes a schema and records it, and
// everything below it, at documentPointer, as the source's walk records its
// schemas.
func decodedAt(t *testing.T, bd *Builder, src string, documentPointer reftable.DocumentPointer) {
	t.Helper()
	var node yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(src), &node))
	js := &schemaRef{}
	require.NoError(t, bd.decode(t.Context(), node.Content[0], js))
	bd.Walk(t.Context(), js, documentPointer)
}

// TestMend_DecodesAgainAMappingTheParserReadAsFalse pins repairFalseBoolSchema: a schema the
// parser read as false from a mapping, as it reads the items above a list of
// items, is decoded again in place, the one held and every reader's, and so
// is each a mending leaves false below it, down to the list, which stays
// false, no deeper than MaxRepairDepth. A written false or null stays undecoded, and
// one whose decoding fails or reads a boolean again stays.
func TestMend_DecodesAgainAMappingTheParserReadAsFalse(t *testing.T) {
	t.Parallel()
	bd := NewBuilder(nil)
	at := func(path string) reftable.DocumentPointer {
		return reftable.DocumentPointer{Pointer: jsontext.Pointer(path)}
	}
	decodedAt(t, bd, chainOf(3), at("/c"))
	held := bd.Bindings().SchemaAt(at("/c/items"))
	require.NotNil(t, held)
	require.True(t, held.IsBool(), "the parser reads the items above a list as false")
	decodedAt(t, bd, "{items: false, not: null}", at("/w"))
	decodedAt(t, bd, chainOf(MaxRepairDepth+2), at("/deep"))
	decodes := 0
	decode := bd.decode
	bd.decode = func(ctx context.Context, node *yaml.Node, js *schemaRef) error {
		decodes++
		return decode(ctx, node, js)
	}
	bd.repairFalseBoolSchema(t.Context())
	assert.Equal(t, 2+MaxRepairDepth, decodes, "a mapping is decoded, and no written false, null or list")

	assert.Same(t, held, bd.Bindings().SchemaAt(at("/c/items")), "mended in place")
	assert.False(t, held.IsBool())
	assert.False(t, bd.Bindings().SchemaAt(at("/c/items/items")).IsBool(), "the next one down is mended in turn")
	assert.True(t, bd.Bindings().SchemaAt(at("/c/items/items/items")).IsBool(), "the list stays as the parser reads it")
	for _, p := range []string{"/w/items", "/w/not"} {
		assert.True(t, bd.Bindings().SchemaAt(at(p)).IsBool(), "%s is written as no mapping", p)
	}
	deep := "/deep" + strings.Repeat("/items", MaxRepairDepth)
	assert.False(t, bd.Bindings().SchemaAt(at(deep)).IsBool(), "MaxRepairDepth repairs deep")
	assert.True(t, bd.Bindings().SchemaAt(at(deep+"/items")).IsBool(), "and none past them")

	for name, decode := range map[string]func(context.Context, *yaml.Node, *schemaRef) error{
		"failing":           func(context.Context, *yaml.Node, *schemaRef) error { return errors.New("planted") },
		"reading a boolean": func(context.Context, *yaml.Node, *schemaRef) error { return nil },
		"failing once it has read": func(ctx context.Context, node *yaml.Node, js *schemaRef) error {
			if err := decodeSchema(ctx, node, js); err != nil {
				return err
			}
			return errors.New("planted")
		},
	} {
		bd := NewBuilder(nil)
		decodedAt(t, bd, chainOf(2), at("/c"))
		bd.decode = decode
		bd.repairFalseBoolSchema(t.Context())
		assert.True(t, bd.Bindings().SchemaAt(at("/c/items")).IsBool(), "a decoding %s leaves it", name)
	}
}

// TestBuild_MendsWhatWasRecordedAndWhatItBuilds pins that Build mends what
// was recorded before it, the source's own schemas, and what building a
// landing records below it.
func TestBuild_MendsWhatWasRecordedAndWhatItBuilds(t *testing.T) {
	t.Parallel()
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("openapi: 3.1.0\ninfo: {title: t, version: '1'}\npaths: {}\n"+
		"components:\n  schemas:\n    A: {$ref: '#/x-lib/S'}\nx-lib: {S: "+chainOf(2)+"}\n"), &root))
	bd := NewBuilder(reftable.Build(t.Context(), &root, reftable.Config{Self: "spec.yaml"}))
	src := reftable.DocumentPointer{Pointer: "/components/schemas/B"}
	decodedAt(t, bd, chainOf(2), src)
	built := bd.Build(t.Context())

	require.Len(t, built, 1)
	assert.False(t, bd.Bindings().SchemaAt(reftable.DocumentPointer{Pointer: "/x-lib/S/items"}).IsBool(), "a landing's")
	assert.False(t, bd.Bindings().SchemaAt(reftable.DocumentPointer{Pointer: src.Pointer + "/items"}).IsBool(), "the source's")
}

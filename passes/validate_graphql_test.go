// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package passes_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/decls"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
	"github.com/dexpace/morphic/passes"
)

func TestValidate_ArgsOutsideGraphQL(t *testing.T) {
	t.Parallel()
	doc := validDoc()
	model := doc.Types["type/m"].(*ir.Model)
	model.Properties[0].Args = []ir.Parameter{
		{Name: ir.Naming{Source: "first"}, Type: ir.TypeRef{Target: "type/primitive/string"}},
	}
	diags := validated(t, doc)
	require.NotEmpty(t, diags)
	assert.Contains(t, irtest.DiagnosticCodes(diags), "pass/args-outside-graphql")
}

// TestValidate_GraphQLReachableTypesAllowArgs drives graphqlReachableTypes: an
// operation with a GraphQL binding makes referenced types reachable (so their
// field arguments are legal), and a self-referential model exercises the
// visited-set skip in the traversal.
func TestValidate_GraphQLReachableTypesAllowArgs(t *testing.T) {
	t.Parallel()
	doc := validDoc()
	doc.Types["type/gql"] = &ir.Model{
		ID: "type/gql",
		Properties: []ir.Property{
			// Self-reference: forces the traversal to re-enqueue an already-seen id.
			{ID: "property/self", Name: ir.Naming{Source: "child"}, WireName: "child",
				Type: ir.TypeRef{Target: "type/gql"}},
			// Field arguments are legal here because the type is GraphQL-reachable.
			{ID: "property/args", Name: ir.Naming{Source: "field"}, WireName: "field",
				Type: ir.TypeRef{Target: "type/primitive/string"},
				Args: []ir.Parameter{{Name: ir.Naming{Source: "first"}, Type: ir.TypeRef{Target: "type/primitive/string"}}}},
		},
	}
	operation := ir.Operation{
		ID:       "q",
		Params:   []ir.Parameter{{Name: ir.Naming{Source: "in"}, Type: ir.TypeRef{Target: "type/gql"}}},
		Bindings: ir.OperationBindings{GraphQL: &ir.GraphQLBinding{Kind: "query", FieldPath: []string{"q"}}},
	}
	doc.Services = []ir.Service{{
		ID:     "s",
		Groups: []ir.OperationGroup{{Operations: []ir.Operation{operation}}},
	}}
	assert.NotContains(t, irtest.DiagnosticCodes(validated(t, doc)), "pass/args-outside-graphql")
}

// TestValidate_ADocRefDoesNotMakeATypeGraphQLReachable pins that prose naming a
// type gives it no GraphQL reach, at either step of the traversal: a type named
// only by a description is not reachable, so its field arguments stay illegal,
// whether the operation root's docs name it or a reachable type's do.
func TestValidate_ADocRefDoesNotMakeATypeGraphQLReachable(t *testing.T) {
	t.Parallel()
	mention := ir.Docs{Description: "see Mentioned", Refs: []ir.DocRef{{StartByte: 4, EndByte: 13, Type: "type/mentioned"}}}
	for _, tc := range []struct {
		name            string
		operation, root ir.Docs
	}{
		{name: "an operation's docs", operation: mention},
		{name: "a reachable type's docs", root: mention},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc := validDoc()
			doc.Types["type/mentioned"] = &ir.Model{ID: "type/mentioned", Properties: []ir.Property{{
				ID: "property/args", Name: ir.Naming{Source: "field"}, WireName: "field",
				Type: ir.TypeRef{Target: "type/primitive/string"},
				Args: []ir.Parameter{{Name: ir.Naming{Source: "first"}, Type: ir.TypeRef{Target: "type/primitive/string"}}},
			}}}
			doc.Types["type/root"] = &ir.Model{ID: "type/root", Docs: tc.root}
			operation := ir.Operation{
				ID:       "q",
				Docs:     tc.operation,
				Params:   []ir.Parameter{{Name: ir.Naming{Source: "in"}, Type: ir.TypeRef{Target: "type/root"}}},
				Bindings: ir.OperationBindings{GraphQL: &ir.GraphQLBinding{Kind: "query", FieldPath: []string{"q"}}},
			}
			doc.Services = []ir.Service{{ID: "s", Groups: []ir.OperationGroup{{Operations: []ir.Operation{operation}}}}}
			assert.Contains(t, irtest.DiagnosticCodes(validated(t, doc)), "pass/args-outside-graphql")
		})
	}
}

// argModel is a model whose one property carries a field argument, so the model
// is legal only where a GraphQL binding reaches it.
func argModel(id ir.TypeID) *ir.Model {
	return &ir.Model{
		ID: id,
		Properties: []ir.Property{{
			ID: ir.PropertyID("property/" + id), Name: ir.Naming{Source: "field"}, WireName: "field",
			Type: ir.TypeRef{Target: "type/primitive/string"},
			Args: []ir.Parameter{{Name: ir.Naming{Source: "since"}, Type: ir.TypeRef{Target: "type/primitive/string"}}},
		}},
	}
}

// TestValidate_GraphQLReachabilityFollowsEveryReference drives the three sites a
// GraphQL-legal model can hang off that an operation does not name directly:
// the event type of a subscription's response stream, the type of another
// property's field argument, and a template instantiation argument.
//
// A subscription binds through a GraphQL binding plus streaming fields on the
// core (ir/bindings.go), so its event model is reachable only through
// ResponseStream.Events. Reachability that missed any of these rejected valid IR
// with a severity-error diagnostic, which is fatal (GitHub #51).
func TestValidate_GraphQLReachabilityFollowsEveryReference(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		bind func(doc *ir.Document, operation *ir.Operation)
	}{
		{"subscription response stream", func(doc *ir.Document, operation *ir.Operation) {
			doc.Types["type/ev"] = argModel("type/ev")
			operation.Streaming = ir.StreamingServer
			operation.ResponseStream = &ir.StreamDetail{Events: &ir.TypeRef{Target: "type/ev"}}
		}},
		{"nested field-argument type", func(doc *ir.Document, operation *ir.Operation) {
			doc.Types["type/inner"] = argModel("type/inner")
			doc.Types["type/outer"] = &ir.Model{
				ID: "type/outer",
				Properties: []ir.Property{{
					ID: "property/outer", Name: ir.Naming{Source: "list"}, WireName: "list",
					Type: ir.TypeRef{Target: "type/primitive/string"},
					Args: []ir.Parameter{{Name: ir.Naming{Source: "filter"}, Type: ir.TypeRef{Target: "type/inner"}}},
				}},
			}
			operation.Params = []ir.Parameter{{Name: ir.Naming{Source: "in"}, Type: ir.TypeRef{Target: "type/outer"}}}
		}},
		{"template instantiation argument", func(doc *ir.Document, operation *ir.Operation) {
			doc.Types["type/arg"] = argModel("type/arg")
			doc.Types["type/page"] = &ir.Model{
				ID: "type/page",
				Instantiation: &ir.TemplateInstantiation{
					Template: "Page",
					Args:     []ir.TemplateArg{{Type: &ir.TypeRef{Target: "type/arg"}}},
				},
			}
			operation.Params = []ir.Parameter{{Name: ir.Naming{Source: "in"}, Type: ir.TypeRef{Target: "type/page"}}}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc := validDoc()
			operation := ir.Operation{ID: "operation/gql", Bindings: ir.OperationBindings{
				GraphQL: &ir.GraphQLBinding{Kind: "subscription", FieldPath: []string{"f"}},
			}}
			tc.bind(doc, &operation)
			doc.Services = []ir.Service{{ID: "s", Groups: []ir.OperationGroup{{Operations: []ir.Operation{operation}}}}}

			assert.NotContains(t, irtest.DiagnosticCodes(validated(t, doc)), "pass/args-outside-graphql")

			// The other half of the proof: the same document with the binding
			// removed must report, or the case would pass on a reachability walk
			// that reaches nothing at all.
			doc.Services[0].Groups[0].Operations[0].Bindings.GraphQL = nil
			assert.Contains(t, irtest.DiagnosticCodes(validated(t, doc)), "pass/args-outside-graphql")
		})
	}
}

// TestValidate_ArgsCheckFailsOpenWhenWalkTruncated covers the polarity flip: the
// legality of Property.Args is decided from a reachability set built by the same
// bounded walk, so past the cap a GraphQL operation goes unseen and the types it
// reaches look unreachable. Accusing them reports a defect that is not there.
func TestValidate_ArgsCheckFailsOpenWhenWalkTruncated(t *testing.T) {
	t.Parallel()
	gqlOperation := func() ir.Operation {
		return ir.Operation{
			ID:       "gql",
			Bindings: ir.OperationBindings{GraphQL: &ir.GraphQLBinding{}},
			Params:   []ir.Parameter{{Name: ir.Naming{Source: "in"}, Type: ir.TypeRef{Target: "type/m"}}},
		}
	}
	withArgs := func(doc *ir.Document) *ir.Document {
		model, ok := doc.Types["type/m"].(*ir.Model)
		require.True(t, ok)
		model.Properties[0].Args = []ir.Parameter{
			{Name: ir.Naming{Source: "first"}, Type: ir.TypeRef{Target: "type/primitive/string"}},
		}
		return doc
	}

	within := irtest.DiagnosticCodes(validated(t, withArgs(nestGroups(127, gqlOperation()))))
	assert.NotContains(t, within, "pass/args-outside-graphql",
		"the binding is visible within the cap, so Args is legal")

	past := irtest.DiagnosticCodes(validated(t, withArgs(nestGroups(200, gqlOperation()))))
	assert.NotContains(t, past, "pass/args-outside-graphql",
		"past the cap the binding went unseen; unreachable-by-truncation is not evidence of illegality")
	assert.Contains(t, past, "ir/walk-truncated", "and the truncation must be reported instead")
}

// TestCheckDanglingRefs_DeepValueTreeIsTruncated drives what this pass does with
// a truncated walk: a value tree nested past the shared cap must not be silently
// under-checked, so Validate turns the walk's flag into a diagnostic rather than
// claiming the document is referentially closed. The bound itself is
// ir.MaxWalkDepth's to hold; this is the reporting half.
func TestCheckDanglingRefs_DeepValueTreeIsTruncated(t *testing.T) {
	t.Parallel()
	value := ir.Value{Kind: ir.ValueNull}
	for range ir.MaxWalkDepth {
		value = ir.Value{Kind: ir.ValueList, List: []ir.Value{value}}
	}
	model := &ir.Model{ID: "type/m", Examples: []ir.Example{{Value: &value}}}
	doc := &ir.Document{Types: ir.TypeRegistry{model.ID: model}}

	diags := danglingRefs(t, doc)
	require.NotEmpty(t, diags)
	assert.Equal(t, "ir/walk-truncated", diags[0].Code)
	assert.Equal(t, ir.SeverityError, diags[0].Severity)
}

// TestAppendTypeIDs_UnmodeledBytesYieldNoReference states the result the byte
// payloads must produce: a preserved JSON blob is opaque data, so bytes that
// happen to spell a type ID are not a reference.
func TestAppendTypeIDs_UnmodeledBytesYieldNoReference(t *testing.T) {
	t.Parallel()
	doc := &ir.Document{Unmodeled: ir.Unmodeled{"openapi:x-thing": {
		Reason: ir.ReasonVendorExtension,
		Value:  ir.RawValue(`"type/ghost/in-bytes"`),
	}}}
	assert.Empty(t, passes.AppendTypeIDs(nil, doc))
}

// TestAppendTypeIDs_ReadsWhatTheTypeGraphReads fills every field of each kind
// and holds what this reflective reader takes from it to ir.TypeEdges, past the
// kind's own ID. A position naming a type without using it is no edge, so it
// must be no reachability root, and nothing else asks that of a new position.
// A position only an operation holds is no field of a kind: this cannot reach it.
func TestAppendTypeIDs_ReadsWhatTheTypeGraphReads(t *testing.T) {
	t.Parallel()
	loadedPackage, err := decls.Load(reflect.TypeFor[ir.Document]().PkgPath())
	require.NoError(t, err)
	kinds, err := loadedPackage.StringConsts("TypeKind")
	require.NoError(t, err)
	require.NotEmpty(t, kinds, "the ir package must declare its type kinds")
	for _, kind := range kinds {
		t.Run(kind.Value, func(t *testing.T) {
			t.Parallel()
			typeDef, ok := ir.NewTypeDef(ir.TypeKind(kind.Value))
			require.True(t, ok, "no concrete type for kind %q", kind.Value)
			irtest.Fill(t, typeDef)
			edges := slices.Collect(ir.TypeEdges(typeDef))
			require.NotEmpty(t, edges, "a filled %s holds no edge, so this compares nothing", kind.Value)
			read := slices.DeleteFunc(passes.AppendTypeIDs(nil, typeDef), func(id ir.TypeID) bool {
				return id == typeDef.Common().ID
			})
			assert.Empty(t, cmp.Diff(edges, read), "mismatch (-edges +read)")
		})
	}
}

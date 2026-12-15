// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan_test

import (
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
	"github.com/dexpace/morphic/ir/irtest"
)

// bindEveryProtocol binds an operation to every protocol, the HTTP bindings
// GET then PUT, writing them in the reverse of the order All lists them in.
func bindEveryProtocol(o *ir.Operation) {
	o.Bindings.OTP = &ir.OTPBinding{Behaviour: "gen_server", Kind: "call"}
	o.Bindings.GraphQL = &ir.GraphQLBinding{Kind: "query", FieldPath: []string{"book"}}
	o.Bindings.Message = &ir.MessageBinding{Channel: "channel/books"}
	bindHTTP("GET", "PUT")(o)
	o.Bindings.RPC = &ir.RPCBinding{System: "grpc", FullMethod: "/books.Books/Get"}
}

// onlyOperation returns the one operation of a document documentOf built
// with one service of one group.
func onlyOperation(doc *ir.Document) *ir.Operation {
	return &doc.Services[0].Groups[0].Operations[0]
}

// singleOperationDoc returns a document of the one operation id, shaped by
// mutate.
func singleOperationDoc(id ir.OperationID, mutate func(*ir.Operation)) *ir.Document {
	return documentOf(ir.Service{ID: "service/one", Groups: []ir.OperationGroup{
		group("group/one", "", []ir.Operation{operation(id, mutate)}),
	}})
}

// TestBuild_ListsEveryBindingInOrder holds All to the RPC binding, then the
// HTTP bindings in their order, then the message, GraphQL and OTP ones,
// whatever order the operation was bound in (T-68), each labelled with its
// protocol and holding the document's own binding, the one its protocol names
// alone.
func TestBuild_ListsEveryBindingInOrder(t *testing.T) {
	t.Parallel()
	doc := singleOperationDoc("operation/every", bindEveryProtocol)
	bindings := onlyOperation(doc).Bindings

	all := build(t, doc, plan.Policy{}).Ops["operation/every"].Bindings.All

	require.Len(t, all, 6)
	want := []plan.Protocol{
		plan.ProtocolRPC, plan.ProtocolHTTP, plan.ProtocolHTTP, plan.ProtocolMessage, plan.ProtocolGraphQL, plan.ProtocolOTP,
	}
	got := make([]plan.Protocol, len(all))
	for index, binding := range all {
		got[index] = binding.Protocol
	}
	assert.Equal(t, want, got)

	assert.Equal(t, plan.ProtoBinding{Protocol: plan.ProtocolRPC, RPC: bindings.RPC}, all[0])
	assert.Equal(t, plan.ProtoBinding{Protocol: plan.ProtocolHTTP, HTTP: &bindings.HTTP[0]}, all[1])
	assert.Equal(t, plan.ProtoBinding{Protocol: plan.ProtocolHTTP, HTTP: &bindings.HTTP[1]}, all[2])
	assert.Equal(t, plan.ProtoBinding{Protocol: plan.ProtocolMessage, Message: bindings.Message}, all[3])
	assert.Equal(t, plan.ProtoBinding{Protocol: plan.ProtocolGraphQL, GraphQL: bindings.GraphQL}, all[4])
	assert.Equal(t, plan.ProtoBinding{Protocol: plan.ProtocolOTP, OTP: bindings.OTP}, all[5])

	assert.Same(t, bindings.RPC, all[0].RPC, "the document's own RPC binding")
	assert.Same(t, &bindings.HTTP[0], all[1].HTTP, "the document's own first HTTP binding")
	assert.Same(t, &bindings.HTTP[1], all[2].HTTP, "the document's own second HTTP binding")
	assert.Same(t, bindings.Message, all[3].Message, "the document's own message binding")
	assert.Same(t, bindings.GraphQL, all[4].GraphQL, "the document's own GraphQL binding")
	assert.Same(t, bindings.OTP, all[5].OTP, "the document's own OTP binding")
}

// TestBuild_SetsNoBodyOnAHeadBindingAlone holds NoBody to an HTTP binding
// whose method is HEAD byte for byte, a method being compared with case (RFC
// 9110 §9.1), and to no binding of another protocol (T-68).
func TestBuild_SetsNoBodyOnAHeadBindingAlone(t *testing.T) {
	t.Parallel()
	doc := singleOperationDoc("operation/head", func(o *ir.Operation) {
		o.Bindings.RPC = &ir.RPCBinding{System: "grpc", FullMethod: "/books.Books/Check"}
		bindHTTP("HEAD", "GET", "head", "Head")(o)
		o.Bindings.Message = &ir.MessageBinding{Channel: "channel/books"}
		o.Bindings.GraphQL = &ir.GraphQLBinding{Kind: "query"}
		o.Bindings.OTP = &ir.OTPBinding{Behaviour: "gen_server"}
	})

	all := build(t, doc, plan.Policy{}).Ops["operation/head"].Bindings.All

	got := make([]bool, len(all))
	for index, binding := range all {
		got[index] = binding.NoBody
	}
	assert.Equal(t, []bool{false, true, false, false, false, false, false, false}, got,
		"rpc, HEAD, GET, head, Head, message, graphql, otp")
}

// TestBuild_AnOperationWithNoBindingEncodesNone holds an operation stating no
// binding to a nil All, so its plan encodes no bindings member, where a bound
// one encodes its bindings.
func TestBuild_AnOperationWithNoBindingEncodesNone(t *testing.T) {
	t.Parallel()
	doc := documentOf(ir.Service{ID: "service/one", Groups: []ir.OperationGroup{group("group/one", "", []ir.Operation{
		operation("operation/unbound", nil),
		operation("operation/bound", bindHTTP("GET")),
	})}})

	built := build(t, doc, plan.Policy{})

	assert.Nil(t, built.Ops["operation/unbound"].Bindings.All)
	unbound, err := json.Marshal(built.Ops["operation/unbound"])
	require.NoError(t, err)
	assert.NotContains(t, string(unbound), `"bindings"`)
	bound, err := json.Marshal(built.Ops["operation/bound"])
	require.NoError(t, err)
	assert.Contains(t, string(bound), `"bindings":{"all":[{"http":{"method":"GET","uriTemplate":"/x",`)
}

// bindParams binds two parameters of widgetDoc's composed model under o's
// first HTTP binding: one in the query, which no style arranges, since the
// model's members are of a type the document does not hold, and one in the
// body, which the plan does not judge. A document holding the model has it
// flattened.
func bindParams(o *ir.Operation) {
	o.Params = append(o.Params,
		ir.Parameter{ID: "param/filters", Type: ir.TypeRef{Target: "type/widget"}},
		ir.Parameter{ID: "param/body", Type: ir.TypeRef{Target: "type/widget"}},
	)
	o.Bindings.HTTP[0].ParamBindings = append(o.Bindings.HTTP[0].ParamBindings,
		ir.HTTPParamBinding{Param: "param/filters", Location: ir.HTTPLocationQuery, WireName: "filters", Style: "form"},
		ir.HTTPParamBinding{Param: "param/body", Location: ir.HTTPLocationBody},
	)
}

// requireUnarranged requires diagnostics to be one warning
// emitters/plan/unarranged-value for each of nodes, in order.
func requireUnarranged(t *testing.T, diagnostics []ir.Diagnostic, nodes ...string) {
	t.Helper()
	got := make([]string, 0, len(diagnostics))
	for _, finding := range diagnostics {
		require.Equal(t, "emitters/plan/unarranged-value", finding.Code)
		require.Equal(t, ir.SeverityWarning, finding.Severity)
		got = append(got, finding.Provenance.Node)
	}
	require.Equal(t, nodes, got)
}

// TestBuild_PairsParamsWithTheParamBindingsByIndex holds Params to one entry
// for each parameter binding of an HTTP binding, in its order, the marked one
// in its place, and to nil on an HTTP binding holding none and on a binding
// of another protocol.
func TestBuild_PairsParamsWithTheParamBindingsByIndex(t *testing.T) {
	t.Parallel()
	doc := arrangedDoc([]arrangementCase{
		{"leaf", "type/string", queryForm(), false},
		{"objects", "type/objects", queryForm(), true},
		{"map", "type/string-map", queryForm(), false},
	})
	bindings := &onlyOperation(doc).Bindings
	bindings.HTTP = append(bindings.HTTP, ir.HTTPBinding{Method: "PUT", URITemplate: "/x"})
	bindings.RPC = &ir.RPCBinding{System: "grpc", FullMethod: "/pkg.Svc/Do"}

	built, diagnostics := plan.Build(doc, irfacts.New(doc), plan.Policy{})

	requireUnarranged(t, diagnostics, "operation/arranged/bindings/http/0/paramBindings/1")
	all := built.Ops["operation/arranged"].Bindings.All
	require.Len(t, all, 3)
	assert.Nil(t, all[0].Params, "an RPC binding")
	assert.Equal(t, []plan.ParamBind{{}, {Text: true}, {}}, all[1].Params)
	assert.Nil(t, all[2].Params, "an HTTP binding holding no parameter binding")
}

// TestBuild_ReadsTheFirstParameterOfAnID holds a binding naming an ID two
// parameters share to the first of them, irverify reporting the second: a
// list of objects there, though the second is a string.
func TestBuild_ReadsTheFirstParameterOfAnID(t *testing.T) {
	t.Parallel()
	doc := irtest.DocOf(arrangementTypes()...)
	doc.Services = []ir.Service{{ID: "service/one", Groups: []ir.OperationGroup{group("group/one", "", []ir.Operation{
		operation("operation/shared", func(o *ir.Operation) {
			o.Params = []ir.Parameter{
				{ID: "param/p", Type: ir.TypeRef{Target: "type/objects"}},
				{ID: "param/p", Type: ir.TypeRef{Target: "type/string"}},
			}
			bindHTTP("GET")(o)
			o.Bindings.HTTP[0].ParamBindings = []ir.HTTPParamBinding{
				{Param: "param/p", Location: ir.HTTPLocationQuery, WireName: "p", Style: "form"},
			}
		}),
	})}}}

	built, diagnostics := plan.Build(doc, irfacts.New(doc), plan.Policy{})

	requireUnarranged(t, diagnostics, "operation/shared/bindings/http/0/paramBindings/0")
	assert.Equal(t, []plan.ParamBind{{Text: true}}, built.Ops["operation/shared"].Bindings.All[0].Params)
}

// TestBuild_ReportsEachBindingOnce holds the findings to one for each marked
// binding, a parameter bound twice in one HTTP binding and again under a
// second being reported at each, in walk order: operations as the walk visits
// them, bindings as All and ParamBindings order them. An operation sharing an
// earlier one's ID is not planned, so not reported, and one the API sends is
// reported as any other.
func TestBuild_ReportsEachBindingOnce(t *testing.T) {
	t.Parallel()
	objects := func(o *ir.Operation) {
		o.Params = []ir.Parameter{{ID: "param/p", Type: ir.TypeRef{Target: "type/objects"}}}
	}
	twice := func(o *ir.Operation) {
		objects(o)
		o.Bindings.HTTP = []ir.HTTPBinding{
			{Method: "GET", URITemplate: "/{p}", ParamBindings: []ir.HTTPParamBinding{
				{Param: "param/p", Location: ir.HTTPLocationHost, WireName: "p"},
				{Param: "param/p", Location: ir.HTTPLocationPath, WireName: "p", Style: "simple"},
			}},
			{Method: "GET", URITemplate: "/q", ParamBindings: []ir.HTTPParamBinding{
				{Param: "param/p", Location: ir.HTTPLocationQuery, WireName: "p", Style: "form"},
			}},
		}
	}
	once := func(o *ir.Operation) {
		objects(o)
		bindHTTP("GET")(o)
		o.Bindings.HTTP[0].ParamBindings = []ir.HTTPParamBinding{
			{Param: "param/p", Location: ir.HTTPLocationHeader, WireName: "p", Style: "simple"},
		}
	}
	inbound := func(o *ir.Operation) {
		once(o)
		o.Bindings.HTTP[0].URITemplate = ""
		o.Bindings.HTTP[0].WebhookName = "event"
		o.Bindings.HTTP[0].Inbound = ir.HTTPInboundWebhook
	}
	doc := irtest.DocOf(arrangementTypes()...)
	doc.Services = []ir.Service{{ID: "service/one", Groups: []ir.OperationGroup{group("group/one", "", []ir.Operation{
		operation("operation/twice", twice),
		operation("operation/once", once),
		operation("operation/twice", once),
		operation("operation/inbound", inbound),
	})}}}

	_, diagnostics := plan.Build(doc, irfacts.New(doc), plan.Policy{})

	requireUnarranged(t, diagnostics,
		"operation/twice/bindings/http/0/paramBindings/0",
		"operation/twice/bindings/http/0/paramBindings/1",
		"operation/twice/bindings/http/1/paramBindings/0",
		"operation/once/bindings/http/0/paramBindings/0",
		"operation/inbound/bindings/http/0/paramBindings/0",
	)
	assert.Contains(t, diagnostics[4].Message, `under GET "event" of operation operation/inbound`,
		"a webhook binding is named by its event")
}

// TestBuild_PlacesAnUnarrangedValueAtItsBinding holds the finding's fields:
// its code and severity, a message naming the location, the wire name or
// prefix, the parameter, the method and template and the operation, each
// source text quoted to 64 characters, and the parameter's own provenance with
// Node at the binding, counted among the HTTP bindings alone.
func TestBuild_PlacesAnUnarrangedValueAtItsBinding(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("w", 70)
	prefix := "x-meta-"
	declared := ir.Provenance{Source: 1, Pointer: "/paths/~1x/put/parameters/0", Position: ir.Position{Line: 9, Column: 7}}
	doc := irtest.DocOf(arrangementTypes()...)
	doc.Services = []ir.Service{{ID: "service/one", Groups: []ir.OperationGroup{group("group/one", "", []ir.Operation{
		operation("operation/fields", func(o *ir.Operation) {
			o.Params = []ir.Parameter{
				{ID: "param/meta", Type: ir.TypeRef{Target: "type/list-map"}, Provenance: declared},
				{ID: "param/long", Type: ir.TypeRef{Target: "type/objects"}},
			}
			o.Bindings.RPC = &ir.RPCBinding{System: "grpc", FullMethod: "/pkg.Svc/Do"}
			o.Bindings.HTTP = []ir.HTTPBinding{{Method: "GET", URITemplate: "/x"}, {
				Method: "PUT", URITemplate: "/" + long,
				ParamBindings: []ir.HTTPParamBinding{
					{Param: "param/long", Location: ir.HTTPLocationQuery, WireName: long, Style: "form"},
					{Param: "param/meta", Location: ir.HTTPLocationHeader, Prefix: &prefix},
				},
			}}
		}),
	})}}}

	_, diagnostics := plan.Build(doc, irfacts.New(doc), plan.Policy{})

	require.Len(t, diagnostics, 2)
	quoted := `"` + strings.Repeat("w", 64) + `"`
	assert.Equal(t, "the query binding "+quoted+" of parameter param/long, under PUT \"/"+strings.Repeat("w", 63)+
		"\" of operation operation/fields, holds a value no style arranges, so its input is its caller's text",
		diagnostics[0].Message)
	want := declared
	want.Node = "operation/fields/bindings/http/1/paramBindings/1"
	assert.Equal(t, ir.NewDiagnostic(ir.SeverityWarning, "emitters/plan/unarranged-value",
		`the header binding prefix "x-meta-" of parameter param/meta, under PUT "/`+strings.Repeat("w", 63)+
			`" of operation operation/fields, holds a value no style arranges, so its input is its caller's text`,
		want), diagnostics[1])
}

// TestBuild_ReportsTheBindingsAfterTheRanking holds the plan's findings to one
// order: the types', the ranking's, the bindings', then the finding that the
// document does not encode.
func TestBuild_ReportsTheBindingsAfterTheRanking(t *testing.T) {
	t.Parallel()
	doc := singleOperationDoc("operation/params", func(o *ir.Operation) {
		bindHTTP("GET")(o)
		bindParams(o)
	})
	doc.Name = "not UTF-8: \xff"
	doc.Types = ir.TypeRegistry{"type/a": &ir.Union{ID: "type/a", WireTagged: true, Discriminator: &ir.Discriminator{}}}

	_, diagnostics := plan.Build(doc, irfacts.New(doc), plan.Policy{ContentRanking: []string{"jsn"}})

	assert.Equal(t, []string{
		"emitters/plan/discriminator-unlocated",
		"emitters/plan/policy-invalid",
		"emitters/plan/unarranged-value",
		"emitters/plan/unencodable",
	}, irtest.DiagCodes(diagnostics))
}

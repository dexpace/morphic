// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan_test

import (
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/ir"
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

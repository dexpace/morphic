// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan

import "github.com/dexpace/morphic/ir"

// Protocol names the [ir.OperationBindings] field a binding comes from, never
// the system speaking it: an RPC binding's RPC.System says which RPC system
// (docs/emitters/plan/bindings.md).
type Protocol string

// The protocols, one for each field of [ir.OperationBindings].
const (
	// ProtocolHTTP is an HTTP binding.
	ProtocolHTTP Protocol = "http"
	// ProtocolRPC is an RPC binding of any system.
	ProtocolRPC Protocol = "rpc"
	// ProtocolMessage is a message binding.
	ProtocolMessage Protocol = "message"
	// ProtocolGraphQL is a GraphQL binding.
	ProtocolGraphQL Protocol = "graphql"
	// ProtocolOTP is an Erlang/OTP binding.
	ProtocolOTP Protocol = "otp"
)

// methodHead is the HTTP method whose responses carry no body (RFC 9110
// §9.3.2), compared with case (RFC 9110 §9.1).
const methodHead = "HEAD"

// BindingView is every binding of an operation, each labelled with its
// protocol (docs/emitters/plan/bindings.md).
type BindingView struct {
	// All holds the operation's RPC binding, then its HTTP bindings in their
	// order, then its message, GraphQL and OTP bindings; nil = it states none.
	// A target lowers the first its capabilities cover, which its request
	// builder, response reader and mock routes read, and the docs name.
	All []ProtoBinding `json:"all,omitempty"`
}

// ProtoBinding is one binding of an operation, the document's own by
// reference, exactly the field its Protocol names set. A target lowering it
// builds requests, reads responses and routes the mock by it, and the docs
// name it. A parameter's placement is read from HTTP.ParamBindings, Params[j]
// being of the entry at j, and a response body's path from
// HTTP.ResponseBodyPath until the plan derives it
// (docs/emitters/plan/bindings.md).
type ProtoBinding struct {
	// HTTP is an http binding: its method, URI template and statuses.
	HTTP *ir.HTTPBinding `json:"http,omitzero"`
	// RPC is an rpc binding, whose System says which RPC system.
	RPC *ir.RPCBinding `json:"rpc,omitzero"`
	// Message is a message binding: its channel, messages and reply.
	Message *ir.MessageBinding `json:"message,omitzero"`
	// GraphQL is a graphql binding: its entry point and field.
	GraphQL *ir.GraphQLBinding `json:"graphql,omitzero"`
	// OTP is an otp binding: its behaviour, process and request tag.
	OTP *ir.OTPBinding `json:"otp,omitzero"`
	// Protocol names the OperationBindings field the binding comes from.
	Protocol Protocol `json:"protocol"`
	// Params holds what the plan derives of each of HTTP.ParamBindings, one
	// entry for each, in its order; nil where the binding holds none and on
	// every binding of another protocol. Build pairs the two, and a decoded
	// plan is not held to it.
	Params []ParamBind `json:"params,omitempty"`
	// NoBody reports an HTTP binding whose method is HEAD, so no response
	// under it carries a body: a target lowering it reads every response of
	// the operation as void, and the docs and the mock say none has a body.
	NoBody bool `json:"noBody,omitzero"`
}

// ParamBind is what the plan derives of one parameter binding, the
// [ir.HTTPParamBinding] at its index in its binding's ParamBindings, which
// holds where and how the parameter is sent. A request's contents, with their
// fields and parts, are OpPlan.RequestText's, and which names of a query, a
// cookie or a form body each binding owns is not derived: neither is built yet
// (GitHub #2136).
type ParamBind struct {
	// Text reports that no style arranges a value of the parameter's type, or
	// of the member its ParamPath names, where it is bound, so the input is
	// its caller's text: a string in a path, a host label or a header, pairs
	// of strings in a query or a cookie
	// (docs/emitters/refine/text.md#a-value-no-style-arranges). The SDK's
	// request type, the mock's reader and the docs read it.
	Text bool `json:"text,omitzero"`
}

// bindingView returns the view of bindings, each the document's own: its RPC
// binding, its HTTP bindings in order, then its message, GraphQL and OTP
// bindings, and a nil All where it holds none.
func bindingView(bindings ir.OperationBindings) BindingView {
	var all []ProtoBinding
	if bindings.RPC != nil {
		all = append(all, ProtoBinding{Protocol: ProtocolRPC, RPC: bindings.RPC})
	}
	for index := range bindings.HTTP {
		binding := &bindings.HTTP[index]
		all = append(all, ProtoBinding{Protocol: ProtocolHTTP, HTTP: binding, NoBody: binding.Method == methodHead})
	}
	if bindings.Message != nil {
		all = append(all, ProtoBinding{Protocol: ProtocolMessage, Message: bindings.Message})
	}
	if bindings.GraphQL != nil {
		all = append(all, ProtoBinding{Protocol: ProtocolGraphQL, GraphQL: bindings.GraphQL})
	}
	if bindings.OTP != nil {
		all = append(all, ProtoBinding{Protocol: ProtocolOTP, OTP: bindings.OTP})
	}
	return BindingView{All: all}
}

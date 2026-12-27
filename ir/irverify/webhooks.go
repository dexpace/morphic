// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"maps"
	"reflect"
	"slices"
	"strconv"

	"github.com/dexpace/morphic/ir"
)

var (
	httpBindingType = reflect.TypeFor[ir.HTTPBinding]()
	operationIDType = reflect.TypeFor[ir.OperationID]()
)

// webhookPath is operationPath and the two types between an Operation and its
// bindings, the path to every HTTPBinding checkWebhookRoutes holds; the carrier
// counts of both are pinned by TestEnumPath_ListsEveryCarrier.
var webhookPath = func() map[reflect.Type]bool {
	path := maps.Clone(operationPath)
	path[reflect.TypeFor[ir.OperationBindings]()] = true
	path[reflect.TypeFor[[]ir.HTTPBinding]()] = true
	return path
}()

// checkWebhookRoutes asserts every ir.HTTPBinding names its route in the field
// Inbound selects, a webhook its event in WebhookName and any other binding its
// template in URITemplate, and that Inbound is a kind ir declares. A binding
// filling the other field gives two answers to whether it is a webhook.
//
// Neither field is required: an empty webhooks-map key is legal and lowers to
// no name. It prunes all but webhookPath, for checkStreamingModes's reason, so
// a binding is held only where webhookPath leads: a new carrier fails
// TestEnumPath_ListsEveryCarrier, which counts carriers and reads no path,
// and the path is widened by hand.
func checkWebhookRoutes(*ir.Document) walkCheck {
	var vs []Violation
	return walkCheck{
		visit: func(value reflect.Value, at ir.WalkPath) bool {
			if value.Type() != httpBindingType {
				return webhookPath[value.Type()]
			}
			if binding, ok := reflect.TypeAssert[ir.HTTPBinding](value); ok {
				vs = appendStrayRoute(vs, binding, at)
			}
			return false
		},
		report: reporting(&vs),
	}
}

// appendStrayRoute reports an Inbound ir does not declare, or else the route
// field binding fills that its Inbound does not select. A binding draws one at
// most: the two route fields exclude each other, and an undeclared kind selects
// neither.
func appendStrayRoute(vs []Violation, binding ir.HTTPBinding, at ir.WalkPath) []Violation {
	webhook := binding.Inbound == ir.HTTPInboundWebhook
	switch {
	case !binding.Inbound.Valid():
		return append(vs, Violation{
			Code:    "ir/unknown-http-inbound",
			Message: "binding carries undeclared inbound kind " + strconv.Quote(string(binding.Inbound)),
			Path:    at.String() + ".Inbound",
		})
	case webhook && binding.URITemplate != "":
		return append(vs, Violation{
			Code: "ir/webhook-route",
			Message: "webhook binding carries URI template " + strconv.Quote(binding.URITemplate) +
				"; a webhook names its event in WebhookName and has no template",
			Path: at.String() + ".URITemplate",
		})
	case !webhook && binding.WebhookName != "":
		return append(vs, Violation{
			Code: "ir/webhook-route",
			Message: "binding that is not a webhook carries webhook name " + strconv.Quote(binding.WebhookName) +
				"; only a webhook binding names an event",
			Path: at.String() + ".WebhookName",
		})
	}
	return vs
}

// checkCallbacks asserts the two halves of a callback agree: every operation an
// HTTP binding lists among its Callbacks is marked a callback, and every one
// marked is listed (docs/ir/http-binding.md). Either alone is how a consumer
// finds a callback, so disagreeing halves give two answers to who sends the
// request. A marked operation is reported at its bindings, a listed one at the
// entry listing it, and a listed ID naming no operation is left to the
// reference checks. It spells a path only for those two, so a document with no
// callbacks costs it nothing.
func checkCallbacks(*ir.Document) walkCheck {
	marked := map[ir.OperationID]string{}
	listed := map[ir.OperationID]string{}
	return walkCheck{
		filter: &operationFilter,
		visit: func(value reflect.Value, path ir.WalkPath) bool {
			if operation, ok := reflect.TypeAssert[ir.Operation](value); ok {
				noteCallbacks(&operation, path, marked, listed)
			}
			return true
		},
		report: func(declarations declarations) []Violation {
			return callbackDisagreements(declarations, marked, listed)
		},
	}
}

// noteCallbacks records where operation, at path, is first marked a callback,
// and where each operation its bindings list among their Callbacks is first
// listed.
func noteCallbacks(operation *ir.Operation, path ir.WalkPath, marked, listed map[ir.OperationID]string) {
	for i, binding := range operation.Bindings.HTTP {
		if _, seen := marked[operation.ID]; binding.Inbound == ir.HTTPInboundCallback && !seen {
			marked[operation.ID] = path.String() + ".Bindings.HTTP"
		}
		for j, cb := range binding.Callbacks {
			for k, id := range cb.Operations {
				if _, seen := listed[id]; !seen {
					listed[id] = path.String() + ".Bindings.HTTP[" + strconv.Itoa(i) + "].Callbacks[" +
						strconv.Itoa(j) + "].Operations[" + strconv.Itoa(k) + "]"
				}
			}
		}
	}
}

// callbackDisagreements reports each operation marked a callback that no
// binding lists, then each listed operation the walk declared that is not
// marked, each in byte order of its ID. A walk cut short read part of the
// bindings, so it claims neither, and the cut is reported.
func callbackDisagreements(declarations declarations, marked, listed map[ir.OperationID]string) []Violation {
	if declarations.truncated {
		return nil
	}
	var vs []Violation
	for _, id := range slices.Sorted(maps.Keys(marked)) {
		if _, ok := listed[id]; !ok {
			vs = append(vs, Violation{
				Code:    "ir/callback-unlisted",
				Message: "operation " + strconv.Quote(string(id)) + " is marked a callback, but no binding lists it among its Callbacks",
				Path:    marked[id],
			})
		}
	}
	if len(listed) == len(marked) && len(vs) == 0 {
		return vs
	}
	held := map[ir.OperationID]bool{}
	for _, decl := range declarations.list() {
		if decl.IDType == operationIDType {
			held[ir.OperationID(decl.ID)] = true
		}
	}
	for _, id := range slices.Sorted(maps.Keys(listed)) {
		if _, ok := marked[id]; !ok && held[id] {
			vs = append(vs, Violation{
				Code:    "ir/callback-unmarked",
				Message: "a binding lists operation " + strconv.Quote(string(id)) + " among its Callbacks, but it is not marked a callback",
				Path:    listed[id],
			})
		}
	}
	return vs
}

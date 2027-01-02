// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation

import (
	"slices"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

func TestWebhooks_WebhookGroup(t *testing.T) {
	t.Parallel()
	spec := `openapi: 3.1.0
info: {title: T, version: "1"}
paths: {}
webhooks:
  newPet:
    post:
      operationId: onNewPet
      responses: {"200": {description: ok}}
`
	svc, diags := lowerServiceSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	var group ir.OperationGroup
	found := false
	for _, operationGroup := range svc.Groups {
		if operationGroup.Name.Hint == "webhooks" {
			group, found = operationGroup, true
		}
	}
	require.True(t, found, "webhook operations land in the webhooks group")
	require.Len(t, group.Operations, 1)
	operation := group.Operations[0]
	assert.Equal(t, ir.OperationID("operation/openapi/webhooks/newPet/post"), operation.ID)
	require.Len(t, operation.Bindings.HTTP, 1)
	assert.Equal(t, ir.HTTPInboundWebhook, operation.Bindings.HTTP[0].Inbound)
	assert.Equal(t, "newPet", operation.Bindings.HTTP[0].WebhookName, "the webhooks-map key names the event")
	assert.Empty(t, operation.Bindings.HTTP[0].URITemplate, "a webhook carries no URI template")
}

// TestWebhooks_KeyIsTheEventName lowers a webhooks-map key as the event's name
// however it is spelled: braces in it are not template variables, and pointer
// escaping is the ID's business, not the name's. The binding carries no URI
// template, and an operation with no operationId takes its hint from the method
// and the key, which the empty template would have dropped.
func TestWebhooks_KeyIsTheEventName(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, key, operationID string
		wantID                 ir.OperationID
		wantName               ir.Naming
	}{
		{"braces, with an operationId", "{tenant}.created", "tenantCreated",
			"operation/openapi/webhooks/{tenant}.created/post", ir.Naming{Source: "tenantCreated", Canonical: "tenant_created"}},
		{"braces, named by the key", "{tenant}.created", "",
			"operation/openapi/webhooks/{tenant}.created/post", ir.Naming{Hint: "post_tenant_created"}},
		{"pointer escapes, named by the key", "a/b~c", "",
			"operation/openapi/webhooks/a~1b~0c/post", ir.Naming{Hint: "post_a_b_c"}},
		{"the empty key", "", "", "operation/openapi/webhooks//post", ir.Naming{Hint: "post"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			operationID := ""
			if tc.operationID != "" {
				operationID = "\n      operationId: " + tc.operationID
			}
			spec := `openapi: 3.1.0
info: {title: T, version: "1"}
paths: {}
webhooks:
  ` + strconv.Quote(tc.key) + `:
    post:` + operationID + `
      responses: {"200": {description: ok}}
`
			svc, diags := lowerServiceSpec(t, spec)
			openapitest.RequireNoErrorDiags(t, diags)
			operation := webhookOperation(t, svc)
			assert.Equal(t, tc.wantID, operation.ID, "the mount pointer, not the event name, identifies the operation")
			assert.Equal(t, tc.wantName, operation.Name)
			require.Len(t, operation.Bindings.HTTP, 1)
			assert.Equal(t, ir.HTTPInboundWebhook, operation.Bindings.HTTP[0].Inbound)
			assert.Equal(t, tc.key, operation.Bindings.HTTP[0].WebhookName, "the key, verbatim")
			assert.Empty(t, operation.Bindings.HTTP[0].URITemplate, "a webhook has no URI template")
		})
	}
}

// webhookOperation returns the one operation of svc's webhooks group.
func webhookOperation(t *testing.T, svc ir.Service) ir.Operation {
	t.Helper()
	i := slices.IndexFunc(svc.Groups, func(operationGroup ir.OperationGroup) bool { return operationGroup.ID == ids.WebhookGroup() })
	require.GreaterOrEqual(t, i, 0, "the service has a webhooks group")
	require.Len(t, svc.Groups[i].Operations, 1, "the webhooks group holds exactly one operation")
	return svc.Groups[i].Operations[0]
}

// TestWebhooks_CallbacksLandInTheWebhooksGroup pins that a webhook operation's
// callbacks are lowered, as a path operation's are, and that their operations
// join it in the webhooks group.
func TestWebhooks_CallbacksLandInTheWebhooksGroup(t *testing.T) {
	t.Parallel()
	spec := `openapi: 3.1.0
info: {title: T, version: "1"}
paths: {}
webhooks:
  newPet:
    post:
      operationId: onNewPet
      callbacks:
        ack:
          '{$request.body#/ack}':
            post:
              operationId: ackPost
              responses: {"200": {description: ok}}
      responses: {"200": {description: ok}}
`
	svc, diags := lowerServiceSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	require.Len(t, svc.Groups, 1)
	group := svc.Groups[0]
	assert.Equal(t, "webhooks", group.Name.Hint)
	byName := openapitest.IndexBy(group.Operations, func(operation ir.Operation) string { return operation.Name.Source })
	hook := openapitest.RequireEntry(t, byName, "onNewPet")
	ack := openapitest.RequireEntry(t, byName, "ackPost", "the callback operation joins the webhook in its group")
	require.Len(t, hook.Bindings.HTTP, 1)
	require.Len(t, hook.Bindings.HTTP[0].Callbacks, 1)
	assert.Equal(t, []ir.OperationID{ack.ID}, hook.Bindings.HTTP[0].Callbacks[0].Operations)
	require.Len(t, ack.Bindings.HTTP, 1)
	assert.Equal(t, ir.HTTPInboundCallback, ack.Bindings.HTTP[0].Inbound, "a callback is not a webhook, though a webhook declares it")
	assert.Empty(t, ack.Bindings.HTTP[0].WebhookName, "the webhook's name stays on the webhook")
	assert.Equal(t, "{$request.body#/ack}", ack.Bindings.HTTP[0].URITemplate)
}

func TestCallbacks_RegisteredAndBound(t *testing.T) {
	t.Parallel()
	spec := openapitest.PathsSpec(`  /subscribe:
    post:
      operationId: sub
      callbacks:
        onEvent:
          '{$request.body#/cb}':
            post:
              operationId: cbPost
              responses: {"200": {description: ok}}
      responses: {"200": {description: ok}}
`)
	svc, diags := lowerServiceSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	require.Len(t, svc.Groups, 1)
	group := svc.Groups[0]
	require.Len(t, group.Operations, 2, "parent op and callback op both registered")
	byName := openapitest.IndexBy(group.Operations, func(operation ir.Operation) string { return operation.Name.Source })
	sub := openapitest.RequireEntry(t, byName, "sub")
	cb := openapitest.RequireEntry(t, byName, "cbPost")
	require.Len(t, sub.Bindings.HTTP, 1)
	require.Len(t, sub.Bindings.HTTP[0].Callbacks, 1)
	call := sub.Bindings.HTTP[0].Callbacks[0]
	assert.Equal(t, "{$request.body#/cb}", call.Expression)
	require.Len(t, call.Operations, 1)
	assert.Equal(t, cb.ID, call.Operations[0])
}

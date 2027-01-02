// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package httpconventions_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/httpconventions"
	"github.com/dexpace/morphic/compilers/openapi/internal/irindex"
	"github.com/dexpace/morphic/ir"
)

// keyed is an operation bound by method, declaring a parameter for each of
// bindings, its location and wire name, under an ID of its own.
func keyed(method string, bindings ...ir.HTTPParamBinding) ir.Operation {
	operation := ir.Operation{ID: "operation/a", Provenance: ir.Provenance{Inferred: "extension-promotion"}}
	hb := ir.HTTPBinding{Method: method, URITemplate: "/a"}
	for i, b := range bindings {
		b.Param = ir.ParameterID("parameter/" + string(rune('a'+i)))
		operation.Params = append(operation.Params, ir.Parameter{ID: b.Param, Name: ir.NamingFor(b.WireName)})
		hb.ParamBindings = append(hb.ParamBindings, b)
	}
	operation.Bindings = ir.OperationBindings{HTTP: []ir.HTTPBinding{hb}}
	return operation
}

// header is a binding of a header parameter under name.
func header(name string) ir.HTTPParamBinding {
	return ir.HTTPParamBinding{Location: ir.HTTPLocationHeader, WireName: name}
}

// TestIdempotency_TheKeyHeaderIsTheToken pins which operations take their
// Idempotency-Key header as their token, marked beside what they carry: one
// sent by a method RFC 9110 does not define as safe, binding exactly one header
// of that name in any case, and stating no idempotency of its own, a webhook's
// and a callback's among them. A safe method, a key outside a header and a
// stated idempotency leave the header unread, unreported.
func TestIdempotency_TheKeyHeaderIsTheToken(t *testing.T) {
	t.Parallel()
	declared := keyed(http.MethodPost, header("Idempotency-Key"))
	declared.Idempotency = ir.Idempotency{Kind: ir.IdempotencySafe}
	twice := keyed(http.MethodPost, header("Idempotency-Key"))
	twice.Bindings.HTTP = append(twice.Bindings.HTTP, twice.Bindings.HTTP[0])
	hook := keyed(http.MethodPost, header("Idempotency-Key"))
	hook.Bindings.HTTP[0].URITemplate, hook.Bindings.HTTP[0].WebhookName = "", "paid"
	callback := keyed(http.MethodPost, header("Idempotency-Key"))
	callback.Bindings.HTTP[0].URITemplate = "{$request.body#/url}"
	for _, tc := range []struct {
		name      string
		operation ir.Operation
		token     ir.ParameterID
	}{
		{"a POST", keyed(http.MethodPost, header("Idempotency-Key")), "parameter/a"},
		{"a PATCH", keyed(http.MethodPatch, header("Idempotency-Key")), "parameter/a"},
		{"a PUT", keyed(http.MethodPut, header("Idempotency-Key")), "parameter/a"},
		{"a DELETE", keyed(http.MethodDelete, header("Idempotency-Key")), "parameter/a"},
		{"a webhook's POST", hook, "parameter/a"},
		{"a callback's POST", callback, "parameter/a"},
		{"the name in lower case, after another header", keyed(http.MethodPost, header("X-Trace"), header("idempotency-key")),
			"parameter/b"},
		{"a GET", keyed(http.MethodGet, header("Idempotency-Key")), ""},
		{"a HEAD", keyed(http.MethodHead, header("Idempotency-Key")), ""},
		{"an OPTIONS", keyed(http.MethodOptions, header("Idempotency-Key")), ""},
		{"a TRACE", keyed(http.MethodTrace, header("Idempotency-Key")), ""},
		{"a QUERY", keyed("QUERY", header("Idempotency-Key")), ""},
		{"a query parameter of the name", keyed(http.MethodPost,
			ir.HTTPParamBinding{Location: ir.HTTPLocationQuery, WireName: "Idempotency-Key"}), ""},
		{"another header", keyed(http.MethodPost, header("X-Idempotency-Key")), ""},
		{"a declared idempotency", declared, ""},
		{"two bindings", twice, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc := oneOperation(tc.operation, registry(nil))
			assert.Empty(t, httpconventions.Infer(httpconventions.Policy{}, defaults(), irindex.New(doc)))
			operation := operationOf(doc)
			if tc.token == "" {
				assert.Equal(t, tc.operation.Idempotency, operation.Idempotency, "the idempotency stays as it was")
				assert.Equal(t, ir.Inferred("extension-promotion"), operation.Provenance.Inferred)
				return
			}
			assert.Equal(t, ir.Idempotency{Kind: ir.IdempotencyToken, TokenParam: tc.token}, operation.Idempotency)
			assert.Equal(t, ir.Inferred("extension-promotion,idempotency-inference"), operation.Provenance.Inferred)
		})
	}
}

// TestIdempotency_ReportsWhatItCannotSettle pins the reports: an operation
// binding the Idempotency-Key header that takes no token, for want of a method
// whose safety is known or of one such header, is reported once at the
// operation, saying why, and keeps its idempotency and marks. One binding no
// such header, sent by a safe method, or stating its idempotency is not.
func TestIdempotency_ReportsWhatItCannotSettle(t *testing.T) {
	t.Parallel()
	const unknown = " is no method a path item's fixed fields declare, so whether it is safe is unknown"
	declared := keyed("LINK", header("Idempotency-Key"))
	declared.Idempotency = ir.Idempotency{Kind: ir.IdempotencyIdempotent}
	for _, tc := range []struct {
		name      string
		operation ir.Operation
		why       string
	}{
		{"a method only additionalOperations declares", keyed("LINK", header("Idempotency-Key")), "LINK" + unknown},
		{"a lower-case method", keyed("post", header("Idempotency-Key")), "post" + unknown},
		{"two headers whose names differ in case", keyed(http.MethodPost, header("Idempotency-Key"),
			header("idempotency-key")), "2 header parameters are named Idempotency-Key, compared without case"},
		{"an unknown method binding the header twice", keyed("LINK", header("Idempotency-Key"),
			header("IDEMPOTENCY-KEY")), "LINK" + unknown},
		{"an unknown method binding no such header", keyed("LINK", header("X-Idempotency-Key")), ""},
		{"a safe method binding the header twice", keyed(http.MethodGet, header("Idempotency-Key"),
			header("idempotency-key")), ""},
		{"an unknown method stating its idempotency", declared, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tc.operation.Provenance.Pointer = "/paths/~1a/link"
			doc := oneOperation(tc.operation, registry(nil))
			diags := httpconventions.Infer(httpconventions.Policy{}, defaults(), irindex.New(doc))
			assert.Equal(t, tc.operation.Idempotency, operationOf(doc).Idempotency, "the idempotency stays as it was")
			assert.Equal(t, ir.Inferred("extension-promotion"), operationOf(doc).Provenance.Inferred, "nothing is marked")
			if tc.why == "" {
				assert.Empty(t, diags)
				return
			}
			assert.Equal(t, []ir.Diagnostic{{Severity: ir.SeverityInfo, Code: "openapi/idempotency-not-inferred",
				Message: "no idempotency token is inferred: " + tc.why, Provenance: ir.Provenance{Pointer: "/paths/~1a/link"}}},
				diags)
		})
	}
}

// TestIdempotency_DisabledReadsNoToken pins the switch: with the policy off,
// an operation the policy would name a token for keeps the idempotency the
// document states, and no mark, and one it would report is not reported.
func TestIdempotency_DisabledReadsNoToken(t *testing.T) {
	t.Parallel()
	off := httpconventions.Policy{Idempotency: httpconventions.IdempotencyInference{Disabled: true}}
	for _, operation := range []ir.Operation{keyed(http.MethodPost, header("Idempotency-Key")),
		keyed("LINK", header("Idempotency-Key"))} {
		doc := oneOperation(operation, registry(nil))
		assert.Empty(t, httpconventions.Infer(off, defaults(), irindex.New(doc)), operation.Bindings.HTTP[0].Method)
		assert.Equal(t, ir.Idempotency{}, operationOf(doc).Idempotency)
		assert.Equal(t, ir.Inferred("extension-promotion"), operationOf(doc).Provenance.Inferred)
	}
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"maps"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

func assertServersVariables(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	require.Len(t, doc.Services, 1)
	require.Len(t, doc.Services[0].Servers, 1, "the service names the document's one server")
	require.Len(t, doc.Servers, 1)
	server, ok := doc.Servers[doc.Services[0].Servers[0]]
	require.True(t, ok, "the service's server is registered")
	assert.Equal(t, "https://{env}.example.com/v1", server.URLTemplate)
	assert.Equal(t, "primary", server.Name.Source,
		"a 3.2 server name is the server's naming, not part of its description")
	require.Len(t, server.Variables, 1)
	serverVariable := server.Variables[0]
	assert.Equal(t, "env", serverVariable.Name)
	assert.Equal(t, new("api"), serverVariable.Default)
	assert.Equal(t, []string{"api", "staging"}, serverVariable.Enum)
}

func assertSecuritySchemes(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	kinds := map[ir.AuthKind]bool{}
	for _, authScheme := range doc.Auth {
		kinds[authScheme.Kind] = true
	}
	assert.True(t, kinds[ir.AuthKindAPIKey])
	assert.True(t, kinds[ir.AuthKindHTTPBasic])
	assert.True(t, kinds[ir.AuthKindHTTPBearer])
	assert.True(t, kinds[ir.AuthKindOAuth2])
	assert.True(t, kinds[ir.AuthKindOpenIDConnect])
	assert.True(t, kinds[ir.AuthKindMutualTLS])
	assertSchemeDetail(t, doc)
}

// assertSchemeDetail pins the per-scheme detail beyond the mechanism kind: the
// annotations any scheme can carry, the RFC 7235 token an unmodelled HTTP scheme
// degrades to, and the two OAuth2 endpoints beyond the token URL.
func assertSchemeDetail(t *testing.T, doc *ir.Document) {
	t.Helper()
	byName := make(map[string]ir.AuthScheme, len(doc.Auth))
	for _, authScheme := range doc.Auth {
		byName[authScheme.Name.Source] = authScheme
	}

	key, ok := byName["apiKeyAuth"]
	require.True(t, ok)
	assert.Equal(t, "Static per-tenant key.", key.Docs.Description)
	assert.NotNil(t, key.Deprecation, "a scheme can be deprecated like any other entity")
	entry, ok := key.Unmodeled["openapi:x-rotation-days"]
	require.True(t, ok, "a scheme's x-* extensions ride on the scheme; got %v", key.Unmodeled)
	assert.Equal(t, ir.ReasonVendorExtension, entry.Reason)

	digest, ok := byName["digestAuth"]
	require.True(t, ok)
	assert.Equal(t, ir.AuthKindCustom, digest.Kind, "only basic and bearer get first-class kinds")
	assert.Equal(t, "digest", digest.HTTPScheme, "the token itself is kept rather than dropped")

	stray, ok := byName["strayFieldAuth"]
	require.True(t, ok)
	assert.Empty(t, stray.BearerFormat, "an apiKey has no bearer-token format to fill")
	kept, ok := stray.Unmodeled["openapi:bearerFormat"]
	require.True(t, ok, "a field the type does not define is kept, not dropped; got %v", stray.Unmodeled)
	assert.Equal(t, ir.ReasonDegradedLowering, kept.Reason)
	assert.Equal(t, ir.RawValue(`"JWT"`), kept.Value, "kept as the document wrote it")

	oauth, ok := byName["oauth2Auth"]
	require.True(t, ok)
	assert.Equal(t, "https://example.com/.well-known/oauth-authorization-server",
		oauth.OAuth2MetadataURL)
	require.Len(t, oauth.Flows, 1)
	assert.Equal(t, "https://example.com/refresh", oauth.Flows[0].RefreshURL)
}

// assertOAuth2NoFlow pins where a flowless oauth2 declaration is reported: once,
// at the declaration, however many of the document's aliases reach it, and
// never for a scheme whose metadata URL states its endpoints or that declares a
// flow. Every entry interns either way (GitHub #646).
func assertOAuth2NoFlow(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	const code = "openapi/oauth2-no-flow"
	reported := map[string]bool{"emptyFlows": true, "unknownFlowsOnly": true}
	byPointer := map[jsontext.Pointer]ir.AuthScheme{}
	for _, authScheme := range doc.Auth {
		byPointer[authScheme.Provenance.Pointer] = authScheme
	}
	for _, name := range []string{
		"aliasFirst", "aliasSecond", "emptyFlows", "unknownFlowsOnly", "metadataOnly", "declaredFlow",
	} {
		authScheme, ok := byPointer[jsontext.Pointer("/components/securitySchemes/"+name)]
		require.True(t, ok, "%s interns, flowless or not", name)
		assert.Equal(t, ir.AuthKindOAuth2, authScheme.Kind, "%s", name)
		var want []ir.Severity
		if reported[name] {
			want = []ir.Severity{ir.SeverityWarning}
		}
		assert.Equal(t, want, diagsAt(diags, code, "/components/securitySchemes/"+name),
			"%s: reported once at a flowless declaration, never at an alias or a control", name)
	}
	n := 0
	for _, diagnostic := range diags {
		if diagnostic.Code == code {
			n++
		}
	}
	assert.Equal(t, 2, n, "two flowless declarations, two reports: %+v", diags)
	assert.Equal(t, "https://example.com/.well-known/oauth-authorization-server",
		byPointer["/components/securitySchemes/metadataOnly"].OAuth2MetadataURL, "the control's metadata URL is kept")
}

// assertOAuthFlowFields pins that a URL written on a flow whose kind does not
// define it is kept in that flow's Unmodeled, in no IR slot, and announced once
// at its own pointer, and that scopes keep the order the document writes them
// (GitHub #865, #639).
func assertOAuthFlowFields(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	byName := make(map[string]ir.AuthScheme, len(doc.Auth))
	for _, authScheme := range doc.Auth {
		byName[authScheme.Name.Source] = authScheme
	}
	const e = "https://example.com/"
	cases := []struct {
		kind, keyword, field string
		// authorize and token are what the flow's own fields lower to; stray is
		// the undefined field's value as the document wrote it.
		authorize, token, stray string
	}{
		{"authorization_code", "authorizationCode", "deviceAuthorizationUrl", e + "authorize", e + "token", e + "device-undefined"},
		{"client_credentials", "clientCredentials", "authorizationUrl", "", e + "token", e + "authorize-undefined"},
		{"implicit", "implicit", "tokenUrl", e + "authorize", "", e + "token-undefined"},
		{"device", "deviceAuthorization", "authorizationUrl", e + "device", e + "token", e + "authorize-undefined"},
	}
	flows := map[string]ir.OAuthFlow{}
	for _, fl := range byName["flowFields"].Flows {
		flows[fl.Kind] = fl
	}
	require.Len(t, flows, len(cases), "every declared flow lowers")
	for _, tc := range cases {
		fl := flows[tc.kind]
		pointer := "/components/securitySchemes/flowFields/flows/" + tc.keyword + "/" + tc.field
		assert.Equal(t, tc.authorize, fl.AuthorizationURL, "%s: only a defined field fills this slot", tc.kind)
		assert.Equal(t, tc.token, fl.TokenURL, "%s: only a defined field fills this slot", tc.kind)
		require.Len(t, fl.Unmodeled, 1, "%s keeps its one undefined field: %v", tc.kind, fl.Unmodeled)
		kept, ok := fl.Unmodeled["openapi:"+tc.field]
		require.True(t, ok, "%s keeps %s; got %v", tc.kind, tc.field, fl.Unmodeled)
		assert.Equal(t, ir.ReasonDegradedLowering, kept.Reason)
		assert.Equal(t, ir.RawValue(`"`+tc.stray+`"`), kept.Value)
		assert.Equal(t, jsontext.Pointer(pointer), kept.Provenance.Pointer)
		assert.Equal(t, []ir.Severity{ir.SeverityInfo}, diagsAt(diags, diag.DegradedConstruct, pointer),
			"%s: announced once at the field", tc.kind)
	}
	var announced int
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.DegradedConstruct {
			announced++
		}
	}
	assert.Equal(t, len(cases), announced, "one announcement per kept field: %+v", diags)

	scoped := byName["scopeOrder"].Flows
	require.Len(t, scoped, 1)
	assert.Empty(t, cmp.Diff([]ir.OAuthScope{
		{Name: "write", Description: "Modify data"},
		{Name: "read", Description: "Read data"},
		{Name: "admin", Description: "Full access"},
	}, scoped[0].Scopes), "scopes keep source order")
}

// assertSecurityUnresolved pins that a requirement stays whole at every carrier
// when a name reaches no mechanism, and what the scheme it names holds.
func assertSecurityUnresolved(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	const (
		declared     ir.AuthID = "auth/openapi/components/securitySchemes/apiKeyAuth"
		undeclared   ir.AuthID = "auth/unresolved/components/securitySchemes/undeclaredAuth"
		upload       ir.AuthID = "auth/unresolved/components/securitySchemes/uploadAuth"
		noMechanism  ir.AuthID = "auth/unresolved/components/securitySchemes/noMechanismAuth"
		brokenRef    ir.AuthID = "auth/unresolved/components/securitySchemes/brokenRefAuth"
		httpNoScheme ir.AuthID = "auth/unresolved/components/securitySchemes/httpNoSchemeAuth"
	)
	require.Len(t, doc.Services, 1)
	assert.Empty(t, cmp.Diff([]ir.AuthRequirement{
		{Schemes: []ir.SchemeUse{{Scheme: declared}}},
		{Schemes: []ir.SchemeUse{{Scheme: undeclared, Scopes: []string{"read"}}}},
		{},
	}, doc.Services[0].Auth, cmpopts.EquateEmpty()), "every option stays, in order")

	byOperation := map[string][]ir.AuthRequirement{
		"bothOp":        {{Schemes: []ir.SchemeUse{{Scheme: undeclared, Scopes: []string{"read", "write"}}, {Scheme: declared}}}},
		"soleOp":        {{Schemes: []ir.SchemeUse{{Scheme: upload}}}},
		"soleAgainOp":   {{Schemes: []ir.SchemeUse{{Scheme: upload}}}},
		"eventOp":       {{Schemes: []ir.SchemeUse{{Scheme: upload}}}},
		"createdOp":     {{Schemes: []ir.SchemeUse{{Scheme: upload}}}},
		"noMechanismOp": {{Schemes: []ir.SchemeUse{{Scheme: noMechanism}}}},
		"brokenRefOp":   {{Schemes: []ir.SchemeUse{{Scheme: brokenRef}}}},
		"noScopesOp":    {{Schemes: []ir.SchemeUse{{Scheme: declared}, {Scheme: undeclared}}}},
	}
	for name, want := range byOperation {
		operation, ok := operationByName(doc, name)
		require.True(t, ok, name)
		assert.Empty(t, cmp.Diff(want, operation.Auth, cmpopts.EquateEmpty()), name)
	}
	inherits, ok := operationByName(doc, "inheritsOp")
	require.True(t, ok)
	assert.Nil(t, inherits.Auth, "an operation writing no security still inherits")
	public, ok := operationByName(doc, "publicOp")
	require.True(t, ok)
	assert.Empty(t, public.Auth)
	assert.NotNil(t, public.Auth, "and security: [] is still explicitly public")

	require.Len(t, doc.Auth, 6, "one scheme per name, however many requirements use it")
	for id, scheme := range doc.Auth {
		if id != declared {
			assert.Equal(t, ir.AuthKindUnresolved, scheme.Kind, id)
		}
	}
	assert.Zero(t, doc.Auth[undeclared].Provenance.Pointer, "no position writes a name nothing declares")
	entry := doc.Auth[noMechanism]
	assert.Equal(t, jsontext.Pointer("/components/securitySchemes/noMechanismAuth"), entry.Provenance.Pointer)
	assert.Equal(t, "Issued by the upload endpoint.", entry.Docs.Description)
	assert.Contains(t, entry.Unmodeled, "openapi:in", "what the entry wrote is kept: %v", entry.Unmodeled)
	assert.Equal(t, "Issued by the account service.", doc.Auth[brokenRef].Docs.Description)
	assert.Contains(t, doc.Auth[brokenRef].Unmodeled, "openapi:$ref", "and where its mechanism was to be found")
	assert.Equal(t, []string{"openapi:bearerFormat", "openapi:type"},
		slices.Sorted(maps.Keys(doc.Auth[httpNoScheme].Unmodeled)), "named by no requirement, and kept all the same")

	var pointers []jsontext.Pointer
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.UnresolvedSecurityScheme {
			assert.Equal(t, ir.SeverityWarning, diagnostic.Severity)
			pointers = append(pointers, diagnostic.Provenance.Pointer)
		}
	}
	assert.Len(t, pointers, 9, "one report at each requirement: %v", pointers)
}

func assertSecurityOrAnd(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	require.Len(t, doc.Services, 1)
	auth := doc.Services[0].Auth
	require.Len(t, auth, 3, "OR of three options in source order")
	assert.Len(t, auth[0].Schemes, 1)
	assert.Len(t, auth[1].Schemes, 2, "the ANDed option requires two schemes together")
	assert.Empty(t, auth[2].Schemes, "the empty option means no auth is acceptable")
	operation, ok := operationByName(doc, "publicOp")
	require.True(t, ok)
	assert.Empty(t, operation.Auth, "security: [] makes the operation explicitly public")
}

// statesKey is the one scheme the security-state cases declare.
const statesKey ir.AuthID = "auth/openapi/components/securitySchemes/apiKey"

// keyed is the requirement naming statesKey alone.
func keyed() ir.AuthRequirement {
	return ir.AuthRequirement{Schemes: []ir.SchemeUse{{Scheme: statesKey}}}
}

// optionalOrKey is the list offering statesKey or no authentication at all.
func optionalOrKey() []ir.AuthRequirement { return []ir.AuthRequirement{{}, keyed()} }

// assertSecurityStatesCase pins the four states of an operation's list, under a
// root requiring the key: inline, on a path item a path mounts by $ref, and on
// webhooks, which inherit nothing whatever the root writes.
func assertSecurityStatesCase(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	assertSecurityStates(t, doc, []ir.AuthRequirement{keyed()}, map[string][]ir.AuthRequirement{
		"absent":               nil,
		"public":               {},
		"optional":             {{}},
		"optionalOrKey":        optionalOrKey(),
		"required":             {keyed()},
		"mountedAbsent":        nil,
		"mountedPublic":        {},
		"mountedOptional":      {{}},
		"mountedOptionalOrKey": optionalOrKey(),
		"mountedRequired":      {keyed()},
		"hookAbsent":           nil,
		"hookRequired":         {keyed()},
	})
}

// assertSecurityRootAbsent pins a document writing no security: its list and
// an operation's left out are nil, and neither reads as public.
func assertSecurityRootAbsent(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	assertSecurityStates(t, doc, nil, map[string][]ir.AuthRequirement{"absent": nil, "public": {}})
}

// assertSecurityRootOptional pins a document whose one requirement is the
// empty one, which is neither public nor left out.
func assertSecurityRootOptional(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	assertSecurityStates(t, doc, []ir.AuthRequirement{{}}, map[string][]ir.AuthRequirement{
		"absent": nil, "required": {keyed()},
	})
}

// assertSecurityStates holds the document's list to root and each operation's,
// by name, to operations, on the compiled document and on the one its JSON
// reads back to, so neither the lowering nor the encoding folds two states into
// one.
func assertSecurityStates(t *testing.T, doc *ir.Document, root []ir.AuthRequirement, operations map[string][]ir.AuthRequirement) {
	t.Helper()
	encoded, err := json.Marshal(doc)
	require.NoError(t, err)
	var back ir.Document
	require.NoError(t, json.Unmarshal(encoded, &back))
	for name, document := range map[string]*ir.Document{"compiled": doc, "read back": &back} {
		require.Len(t, document.Services, 1, name)
		assertAuthState(t, name+", the document", root, document.Services[0].Auth)
		for operation, want := range operations {
			got, ok := operationByName(document, operation)
			require.True(t, ok, "%s: %s", name, operation)
			assertAuthState(t, name+", "+operation, want, got.Auth)
		}
	}
}

// assertAuthState holds got to want, nil apart from empty: a comparison reading
// both as empty passes an inheriting list for a public one.
func assertAuthState(t *testing.T, where string, want, got []ir.AuthRequirement) {
	t.Helper()
	if want == nil {
		require.Nil(t, got, "%s: left out, it inherits", where)
		return
	}
	require.NotNil(t, got, "%s: written, it does not inherit", where)
	if len(want) == 0 {
		require.Empty(t, got, "%s: written empty, it is public", where)
		return
	}
	// Below the list, an empty scope list is no state of its own.
	assert.Empty(t, cmp.Diff(want, got, cmpopts.EquateEmpty()), where)
}

// assertSecurityRootEmpty pins the document's half of absent against empty: a
// root `security: []` lowers to a non-nil, empty list, where a root writing none
// leaves nil. It shares no spec with assertSecurityOrAnd, since one document has
// one root list. An operation still inherits it by writing nothing, and
// overrides it by writing its own.
func assertSecurityRootEmpty(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	const bearer ir.AuthID = "auth/openapi/components/securitySchemes/bearerAuth"
	assertSecurityStates(t, doc, []ir.AuthRequirement{}, map[string][]ir.AuthRequirement{
		"inheritsTheRoot":  nil,
		"overridesTheRoot": {{Schemes: []ir.SchemeUse{{Scheme: bearer}}}},
	})
}

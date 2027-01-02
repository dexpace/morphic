// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// TestAuthScheme_JSONContract pins AuthScheme's omitempty contract — Name,
// Docs, and Provenance carry no omitempty (every scheme has a naming, a
// possibly-empty docs object, and provenance), while every scheme-kind-
// specific field (Location, KeyName, Flows, …) stays optional since only the fields
// relevant to Kind are ever populated — and that a fully populated AuthScheme
// — covering the OAuth2 shape with multiple flows — round-trips.
func TestAuthScheme_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.AuthScheme{}, `{"name":{},"docs":{},"provenance":{"source":0}}`,
		ir.AuthScheme{
			ID:           "auth/openapi/oauth2",
			Name:         populatedNaming(),
			Kind:         ir.AuthKindOAuth2,
			Docs:         populatedDocs(),
			Deprecation:  populatedDeprecation(),
			Location:     "header",
			KeyName:      "Authorization",
			HTTPScheme:   "bearer",
			BearerFormat: "JWT",
			Flows: []ir.OAuthFlow{
				{
					Kind:             "authorization_code",
					AuthorizationURL: "https://example.com/authorize",
					TokenURL:         "https://example.com/token",
					RefreshURL:       "https://example.com/refresh",
					Scopes: []ir.OAuthScope{
						{Name: "write", Description: "write access"},
						{Name: "read", Description: "read access"},
						{Name: "openid"},
					},
					TokenEndpointAuthMethods: []string{"private_key_jwt", "client_secret_basic"},
					Unmodeled:                populatedUnmodeled(),
				},
				{Kind: "client_credentials", TokenURL: "https://example.com/token"},
			},
			OAuth2MetadataURL: "https://example.com/.well-known/oauth-authorization-server",
			OpenIDConnectURL:  "https://example.com/.well-known/openid-configuration",
			Credentials:       &ir.TypeRef{Target: "type/openapi/components/schemas/Credentials"},
			Unmodeled:         populatedUnmodeled(),
			Provenance:        populatedProvenance(),
		})
}

// TestAuthKind_Constants pins the on-disk spelling of every AuthKind value.
// AuthKind strings are the wire format compilers write into Document.Auth; a
// typo fix later would be an unannounced breaking change to every golden IR
// snapshot, exactly like the PrimitiveKind/PresenceKind constants in types.go.
func TestAuthKind_Constants(t *testing.T) {
	t.Parallel()
	assertConstantSpellings(t, map[ir.AuthKind]string{
		ir.AuthKindAPIKey:               "api_key",
		ir.AuthKindHTTPBasic:            "http_basic",
		ir.AuthKindHTTPBearer:           "http_bearer",
		ir.AuthKindOAuth2:               "oauth2",
		ir.AuthKindOpenIDConnect:        "openid_connect",
		ir.AuthKindMutualTLS:            "mutual_tls",
		ir.AuthKindUserPassword:         "user_password",
		ir.AuthKindX509:                 "x509",
		ir.AuthKindSymmetricEncryption:  "symmetric_encryption",
		ir.AuthKindAsymmetricEncryption: "asymmetric_encryption",
		ir.AuthKindSASLPlain:            "sasl_plain",
		ir.AuthKindSASLSCRAMSHA256:      "sasl_scram_sha256",
		ir.AuthKindSASLSCRAMSHA512:      "sasl_scram_sha512",
		ir.AuthKindSASLGSSAPI:           "sasl_gssapi",
		ir.AuthKindCustom:               "custom",
		ir.AuthKindUnresolved:           "unresolved",
	}, "unspecified")
}

// TestOAuthFlow_ZeroValueShape pins OAuthFlow's omitempty contract: every
// field is optional, since only the flow kinds present in Scheme.Flows carry
// meaning for a given AuthScheme.
func TestOAuthFlow_ZeroValueShape(t *testing.T) {
	t.Parallel()
	assertZeroValueShape(t, ir.OAuthFlow{}, `{}`)
}

// TestOAuthFlow_ScopesKeepSourceOrder pins that a flow's scopes marshal in
// the order they were written, not sorted: the author's order is what
// documentation and consent screens show.
func TestOAuthFlow_ScopesKeepSourceOrder(t *testing.T) {
	t.Parallel()
	flow := ir.OAuthFlow{Scopes: []ir.OAuthScope{
		{Name: "write", Description: "Modify data"},
		{Name: "read", Description: "Read data"},
		{Name: "admin"},
	}}
	got := assertDeterministicMarshal(t, flow)
	assert.Contains(t, got,
		`"scopes":[{"name":"write","description":"Modify data"},{"name":"read","description":"Read data"},{"name":"admin"}]`)
}

// TestOAuthScope_JSONContract pins that a scope always spells its name, an
// empty one included, since the name is what a token request sends, while a
// scope with no description leaves the key out.
func TestOAuthScope_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.OAuthScope{}, `{"name":""}`,
		ir.OAuthScope{Name: "read", Description: "Read data"})
}

// TestAuthRequirement_JSONContract pins AuthRequirement's omitempty contract
// — Schemes is optional, since an empty AuthRequirement ("no auth is one
// acceptable choice") is itself meaningful within the enclosing OR-slice and
// must marshal compactly — and that an AuthRequirement with multiple
// SchemeUses (an AND-of-schemes option) round-trips in source order.
func TestAuthRequirement_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.AuthRequirement{}, `{}`, ir.AuthRequirement{
		Schemes: []ir.SchemeUse{
			{Scheme: "auth/oauth2", Scopes: []string{"read", "write"}},
			{Scheme: "auth/apiKey"},
		},
	})
}

// TestSchemeUse_JSONContract pins SchemeUse's omitempty contract (both fields
// are optional) and that a populated SchemeUse round-trips with its scope
// list in source order.
func TestSchemeUse_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.SchemeUse{}, `{}`,
		ir.SchemeUse{Scheme: "auth/oauth2", Scopes: []string{"z-scope", "a-scope", "m-scope"}})
}

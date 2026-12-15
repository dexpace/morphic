// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package specrules

// securityObjects returns the objects that describe how a request is authorized.
func securityObjects() []Object {
	return []Object{
		securitySchemeObject(), oauthFlowsObject(), oauthFlowObject(), securityRequirementObject(),
	}
}

// securitySchemeObject is the Security Scheme Object.
func securitySchemeObject() Object {
	return Object{
		Kind: SecurityScheme, Name: "Security Scheme Object", Extensible: true, Referenceable: Always(),
		Fields: securitySchemeFields(), Rules: securitySchemeRules(),
	}
}

// securitySchemeFields are the fields of the Security Scheme Object.
func securitySchemeFields() []Field {
	cite := sectioned("Security Scheme Object")
	types := []Value{val("apiKey"), val("http"), valFrom("mutualTLS", V31), val("oauth2"), val("openIdConnect")}
	return []Field{
		field("type", String, cite(V30, "**REQUIRED**. The type of the security scheme.")).
			required(Always()).ownedBy(ownerAuth).admits(types...),
		field("description", String, cite(V30, "A description for security scheme.")),
		field("name", String, cite(V30, "**REQUIRED**. The name of the header, query or cookie parameter to be used.")),
		field("in", String, cite(V30, "**REQUIRED**. The location of the API key.")).admits(vals("query", "header", "cookie")...),
		field("scheme", String, cite(V30, "**REQUIRED**. The name of the HTTP Authentication scheme to be used in the")),
		field("bearerFormat", String, cite(V30, "A hint to the client to identify how the bearer token is formatted.")),
		objectOf("flows", OAuthFlows, cite(V30, "**REQUIRED**. An object containing configuration information for the flow types supported.")),
		field("openIdConnectUrl", String, cite(V30, "**REQUIRED**. [Well-known URL]")).formatted(URI),
		field("oauth2MetadataUrl", String, cite(V32, "URL to the OAuth2 authorization server metadata")).
			during(From(V32)).formatted(URI),
		field("deprecated", Boolean, cite(V32, "Declares this security scheme to be deprecated.")).during(From(V32)),
	}
}

// securitySchemeRules are the rules of the Security Scheme Object: the fields
// each type requires.
func securitySchemeRules() []Rule {
	cite := sectioned("Security Scheme Object")
	need := func(name, kind, sentence string) Rule {
		return requiredWhen(Always(), name, when(term("type", kind)), cite(V30, sentence))
	}
	return append(securitySchemeTokens(), []Rule{
		need("name", "apiKey", "**REQUIRED**. The name of the header, query or cookie parameter to be used."),
		need("in", "apiKey", "**REQUIRED**. The location of the API key."),
		need("scheme", "http", "**REQUIRED**. The name of the HTTP Authentication scheme to be used in the").
			owned(ownerAuth),
		need("flows", "oauth2", "**REQUIRED**. An object containing configuration information for the flow types supported."),
		need("openIdConnectUrl", "openIdConnect", "**REQUIRED**. [Well-known URL]"),
	}...)
}

// securitySchemeTokens are the rules that hold the names a scheme sends to the
// grammars of the HTTP specifications it points to.
func securitySchemeTokens() []Rule {
	cite := sectioned("Security Scheme Object")
	parameterCite := sectioned("Parameter Object")
	name := "**REQUIRED**. The name of the header, query or cookie parameter to be used."
	return []Rule{
		syntax(Always(), "name", Token, when(term("type", "apiKey"), term("in", "header")),
			cite(V30, name),
			parameterCite(V30, "Note that [RFC7230](https://tools.ietf.org/html/rfc7230#section-3.2) states header names are case insensitive."),
			parameterCite(V32, "Note that [RFC9110](https://www.rfc-editor.org/rfc/rfc9110.html#section-5.1) states header names are case-insensitive.")),
		syntax(Always(), "name", Token, when(term("type", "apiKey"), term("in", "cookie")),
			cite(V30, name), parameterCite(V30, "cookie - Used to pass a specific cookie value to the API.")),
		syntax(Through(V31), "scheme", AuthScheme, when(term("type", "http")),
			cite(V30, "The name of the HTTP Authentication scheme to be used in the [Authorization header as defined in RFC7235](https://tools.ietf.org/html/rfc7235#section-5.1).")),
		syntax(From(V32), "scheme", AuthScheme, when(term("type", "http")),
			cite(V32, "The name of the HTTP Authentication scheme to be used in the [Authorization header as defined in RFC9110](https://www.rfc-editor.org/rfc/rfc9110.html#section-16.4.1).")),
	}
}

// oauthFlowsObject is the OAuth Flows Object.
func oauthFlowsObject() Object {
	cite := sectioned("OAuth Flows Object")
	return Object{
		Kind: OAuthFlows, Name: "OAuth Flows Object", Extensible: true,
		Fields: []Field{
			objectOf("implicit", OAuthFlow, cite(V30, "Configuration for the OAuth Implicit flow")),
			objectOf("password", OAuthFlow, cite(V30, "Configuration for the OAuth Resource Owner Password flow")),
			objectOf("clientCredentials", OAuthFlow, cite(V30, "Configuration for the OAuth Client Credentials flow.")),
			objectOf("authorizationCode", OAuthFlow, cite(V30, "Configuration for the OAuth Authorization Code flow.")),
			objectOf("deviceAuthorization", OAuthFlow, cite(V32, "Configuration for the OAuth Device Authorization flow.")).
				during(From(V32)),
		},
	}
}

// oauthFlowObject is the OAuth Flow Object. The URLs a flow requires depend on
// the flow, which is the key its parent holds it under.
func oauthFlowObject() Object {
	cite := sectioned("OAuth Flow Object")
	held := func(flows ...string) []Term { return when(term("$key", flows...)) }
	return Object{
		Kind: OAuthFlow, Name: "OAuth Flow Object", Extensible: true,
		Fields: []Field{
			field("authorizationUrl", String, cite(V30, "**REQUIRED**. The authorization URL to be used for this flow.")).formatted(URI),
			field("deviceAuthorizationUrl", String, cite(V32, "**REQUIRED**. The device authorization URL to be used for this flow.")).
				during(From(V32)).formatted(URI),
			field("tokenUrl", String, cite(V30, "**REQUIRED**. The token URL to be used for this flow.")).formatted(URI),
			field("refreshUrl", String, cite(V30, "The URL to be used for obtaining refresh tokens.")).formatted(URI),
			field("scopes", StringMap, cite(V30, "**REQUIRED**. The available scopes for the OAuth2 security scheme.")).
				required(Always()),
		},
		Rules: []Rule{
			requiredWhen(Always(), "authorizationUrl", held("implicit", "authorizationCode"),
				cite(V30, "**REQUIRED**. The authorization URL to be used for this flow.")),
			requiredWhen(Through(V31), "tokenUrl", held("password", "clientCredentials", "authorizationCode"),
				cite(V30, "**REQUIRED**. The token URL to be used for this flow.")),
			requiredWhen(From(V32), "tokenUrl",
				held("password", "clientCredentials", "authorizationCode", "deviceAuthorization"),
				cite(V32, "**REQUIRED**. The token URL to be used for this flow.")),
			requiredWhen(From(V32), "deviceAuthorizationUrl", held("deviceAuthorization"),
				cite(V32, "**REQUIRED**. The device authorization URL to be used for this flow.")),
		},
	}
}

// securityRequirementObject is the Security Requirement Object. It is all
// pattern: each key names a scheme, each value lists scopes. From 3.2 a key
// that is no component name may be a scheme's URI (SecurityRules).
func securityRequirementObject() Object {
	cite := sectioned("Security Requirement Object")
	return Object{
		Kind: SecurityRequirement, Name: "Security Requirement Object",
		Patterned: []Pattern{
			pattern("{name}", StringList, 0,
				cite(V30, "Each name MUST correspond to a security scheme which is declared in the")).during(Through(V31)),
			pattern("{name}", StringList, 0,
				cite(V32, "Each name or URI MUST correspond to a security scheme as described above."),
				cite(V32, "Property names that are identical to a component name under the Components Object MUST be treated as a component name.")).
				during(From(V32)).byURI(),
		},
	}
}

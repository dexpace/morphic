// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package specrules

// dialect is a JSON Schema dialect a 3.1 or 3.2 Schema Object can declare,
// through its `$schema` or its document's jsonSchemaDialect: the URI naming
// it, what builds the keywords it reads in place of the minor's, nil where
// they are the minor's own, the rules it states beyond the Schema Object's,
// whether it ignores the keywords beside a `$ref`, as the drafts before
// 2019-09 do, and, for a draft, whether true and false are schemas, as
// they do from draft 6. The keywords are built only for a dialect a schema
// names, so a compile naming none pays for no row of one.
type dialect struct {
	id               string
	keywords         func() []Field
	rules            func() []Rule
	cites            []Cite
	ignoresRefFields bool
	booleans         bool
}

// schemaDialects are the dialects the table has rows for: the OAS dialect and
// JSON Schema 2020-12, whose keywords are the minor's, and the JSON Schema
// drafts before them. Each is named by the id its meta-schema declares: the
// OAS dialect's by the one OpenAPI names, and by each dated one its
// meta-schema is published under for 3.1 and 3.2, as tooling may support
// values of `$schema` besides.
func schemaDialects() []dialect {
	cite := sectioned("Schema Object")
	defined := cite(V31, "in addition to the vocabularies as specified in the JSON Schema Specification Draft 2020-12")
	others := cite(V31, "This allows use of Schema Objects which comply with other drafts of JSON Schema than the default Draft 2020-12 support.")
	published := []Cite{cite(V31, "and MAY support additional values of `$schema`.")}
	return []dialect{
		{id: "https://spec.openapis.org/oas/3.1/dialect/base", cites: []Cite{cite(V31, "The OpenAPI Schema Object dialect for this "+
			"version of the specification is identified by the URI `https://spec.openapis.org/oas/3.1/dialect/base`")}},
		{id: "https://spec.openapis.org/oas/3.1/dialect/2024-10-25", cites: published},
		{id: "https://spec.openapis.org/oas/3.1/dialect/2024-11-10", cites: published},
		{id: "https://spec.openapis.org/oas/3.2/dialect/2025-09-17", cites: published},
		{id: "https://spec.openapis.org/oas/3.2/dialect/2026-02-26", cites: published},
		{id: "https://json-schema.org/draft/2020-12/schema", cites: []Cite{defined}},
		{id: "https://json-schema.org/draft/2019-09/schema", keywords: draft2019Keywords, booleans: true, cites: []Cite{others}},
		{id: "http://json-schema.org/draft-07/schema#", keywords: draft07Keywords, rules: draft07Rules, ignoresRefFields: true,
			booleans: true, cites: []Cite{others, jsonSchemaText(TextDraft07Core)(`8.3. Schema References With "$ref"`,
				`All other properties in a "$ref" object MUST be ignored.`)}},
		{id: "http://json-schema.org/draft-06/schema#", keywords: draft06Keywords, rules: draft06Rules, ignoresRefFields: true,
			booleans: true, cites: []Cite{others, jsonSchemaText(TextDraft06Core)(`8. Schema references with $ref`,
				`All other properties in a "$ref" object MUST be ignored.`)}},
		{id: "http://json-schema.org/draft-04/schema#", keywords: draft04Keywords, rules: draft04Rules, ignoresRefFields: true,
			cites: []Cite{others, jsonSchemaText(TextJSONReference03)("3. Syntax",
				`Any members other than "$ref" in a JSON Reference object SHALL be ignored.`)}},
	}
}

// jsonSchemaText returns a constructor of citations of the JSON Schema text
// named, under one of its headings.
func jsonSchemaText(text Text) func(section, sentence string) Cite {
	return func(section, sentence string) Cite {
		return Cite{Text: text, Section: section, Sentence: sentence}
	}
}

// draft04Keywords are the keywords of JSON Schema draft 4: its core text's and
// its validation text's. Each is defined at every minor that lets a schema
// declare a dialect.
func draft04Keywords() []Field {
	core := jsonSchemaText(TextDraft04Core)
	ref := jsonSchemaText(TextJSONReference03)("3. Syntax", "A JSON Reference is a JSON object, which contains a member named")
	validation := jsonSchemaText(TextDraft04Validation)
	minorVersionRange := From(V31)
	integer := "The value of this keyword MUST be an integer."
	return []Field{
		keyword("$schema", String, minorVersionRange, core(`6.1. Purpose`, `this URI MUST be both absolute and normalized.`)).formatted(AbsoluteURI),
		keyword("id", String, minorVersionRange, core(`7.2.1. Valid values`, `The value for this keyword MUST be a string, and MUST be a valid URI.`)).formatted(URI),
		keyword("$ref", String, minorVersionRange, ref).formatted(URI),
		keyword("multipleOf", PositiveNumber, minorVersionRange, validation(`5.1.1.1. Valid values`, `The value of "multipleOf" MUST be a JSON number.`)),
		keyword("maximum", Number, minorVersionRange, validation(`5.1.2.1. Valid values`, `The value of "maximum" MUST be a JSON number.`)),
		keyword("exclusiveMaximum", Boolean, minorVersionRange, validation(`5.1.2.1. Valid values`, `"exclusiveMaximum" MUST be a boolean.`)),
		keyword("minimum", Number, minorVersionRange, validation(`5.1.3.1. Valid values`, `The value of "minimum" MUST be a JSON number.`)),
		keyword("exclusiveMinimum", Boolean, minorVersionRange, validation(`5.1.3.1. Valid values`, `"exclusiveMinimum" MUST be a boolean.`)),
		keyword("maxLength", Natural, minorVersionRange, validation(`5.2.1.1. Valid values`, integer)),
		keyword("minLength", Natural, minorVersionRange, validation(`5.2.2.1. Valid values`, integer)),
		keyword("pattern", String, minorVersionRange, validation(`5.2.3.1. Valid values`, `The value of this keyword MUST be a string.`)),
		schemaOf("additionalItems", minorVersionRange, validation(`5.3.1.1. Valid values`, `The value of "additionalItems" MUST be either a boolean or an object.`)).
			also(Boolean, minorVersionRange),
		schemaOf("items", minorVersionRange, validation(`5.3.1.1. Valid values`, `The value of "items" MUST be either an object or an array.`)).also(List, minorVersionRange),
		keyword("maxItems", Natural, minorVersionRange, validation(`5.3.2.1. Valid values`, integer)),
		keyword("minItems", Natural, minorVersionRange, validation(`5.3.3.1. Valid values`, integer)),
		keyword("uniqueItems", Boolean, minorVersionRange, validation(`5.3.4.1. Valid values`, `The value of this keyword MUST be a boolean.`)),
		keyword("maxProperties", Natural, minorVersionRange, validation(`5.4.1.1. Valid values`, integer)),
		keyword("minProperties", Natural, minorVersionRange, validation(`5.4.2.1. Valid values`, integer)),
		keyword("required", StringList, minorVersionRange, validation(`5.4.3.1. Valid values`, `The value of this keyword MUST be an array.`)),
		schemaOf("additionalProperties", minorVersionRange, validation(`5.4.4.1. Valid values`, `The value of "additionalProperties" MUST be a boolean or an object.`)).
			also(Boolean, minorVersionRange),
		schemaMapOf("properties", minorVersionRange, validation(`5.4.4.1. Valid values`, `The value of "properties" MUST be an object.`)),
		schemaMapOf("patternProperties", minorVersionRange, validation(`5.4.4.1. Valid values`, `The value of "patternProperties" MUST be an object.`)),
		keyword("dependencies", RawMap, minorVersionRange, validation(`5.4.5.1. Valid values`, `This keyword's value MUST be an object.`)),
		keyword("enum", RawList, minorVersionRange, validation(`5.5.1.1. Valid values`, `The value of this keyword MUST be an array.`)),
		keyword("type", String, minorVersionRange, validation(`5.5.2.1. Valid values`, `The value of this keyword MUST be either a string or an array.`)).
			admits(vals("array", "boolean", "integer", "null", "number", "object", "string")...).also(StringList, minorVersionRange),
		schemasOf("allOf", minorVersionRange, validation(`5.5.3.1. Valid values`, `This keyword's value MUST be an array.`)),
		schemasOf("anyOf", minorVersionRange, validation(`5.5.4.1. Valid values`, `This keyword's value MUST be an array.`)),
		schemasOf("oneOf", minorVersionRange, validation(`5.5.5.1. Valid values`, `This keyword's value MUST be an array.`)),
		schemaOf("not", minorVersionRange, validation(`5.5.6.1. Valid values`, `This keyword's value MUST be an object.`)),
		schemaMapOf("definitions", minorVersionRange, validation(`5.5.7.1. Valid values`, `This keyword's value MUST be an object.`)),
		keyword("title", String, minorVersionRange, validation(`6.1.1. Valid values`, `The value of both of these keywords MUST be a string.`)),
		keyword("description", String, minorVersionRange, validation(`6.1.1. Valid values`, `The value of both of these keywords MUST be a string.`)),
		keyword("default", AnyShapeUnchecked, minorVersionRange, validation(`6.2.1. Valid values`, `There are no restrictions placed on the value of this keyword.`)),
		keyword("format", String, minorVersionRange, validation(`7.1. Foreword`, `It MUST be a string.`)),
	}
}

// draft04Rules are what JSON Schema draft 4 requires of its keywords' values
// beyond the Schema Object's rules: `required` holds an entry, and each entry
// of `dependencies` is a list of one or more distinct strings, or a schema.
func draft04Rules() []Rule {
	validation := jsonSchemaText(TextDraft04Validation)
	dependenciesRule := code(From(V31), "dependencies", "",
		validation(`5.4.5.1. Valid values`, `Each value of this object MUST be either an object or an array.`),
		validation(`5.4.5.1. Valid values`, `If the value is an array, it MUST have at least one element.`))
	dependenciesRule.Min = 1
	return []Rule{
		count(From(V31), Must, "required", 0, validation(`5.4.3.1. Valid values`, `This array MUST have at least one element.`)),
		dependenciesRule,
	}
}

// draft06Rules are what JSON Schema draft 6 requires of its keywords' values
// beyond the Schema Object's rules: each entry of `dependencies` is a list of
// distinct strings, or a schema.
func draft06Rules() []Rule {
	validation := jsonSchemaText(TextDraft06Validation)
	return []Rule{code(From(V31), "dependencies", "",
		validation(`6.21. dependencies`, `Each dependency value MUST be an array or a valid JSON Schema.`),
		validation(`6.21. dependencies`, `If the dependency value is an array, each element in the array, if any, MUST be a string, and MUST be unique.`))}
}

// draft07Rules are draft06Rules as JSON Schema draft 7 states them.
func draft07Rules() []Rule {
	validation := jsonSchemaText(TextDraft07Validation)
	return []Rule{code(From(V31), "dependencies", "",
		validation(`6.5.7. dependencies`, `Each dependency value MUST be an array or a valid JSON Schema.`),
		validation(`6.5.7. dependencies`, `If the dependency value is an array, each element in the array, if any, MUST be a string, and MUST be unique.`))}
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package specrules

// parameterObjects returns the objects that describe how a value is sent.
func parameterObjects() []Object {
	return []Object{
		parameterObject(), headerObject(), requestBodyObject(), mediaTypeObject(), encodingObject(),
	}
}

// styleValues are the serializations a parameter's style names, each with the
// locations that admit it.
func styleValues() []Value {
	return []Value{
		valWhen("matrix", Always(), term("in", "path")),
		valWhen("label", Always(), term("in", "path")),
		valWhen("simple", Always(), term("in", "path", "header")),
		valWhen("form", Always(), term("in", "query", "cookie")),
		valWhen("spaceDelimited", Always(), term("in", "query")),
		valWhen("pipeDelimited", Always(), term("in", "query")),
		valWhen("deepObject", Always(), term("in", "query")),
		valWhen("cookie", From(V32), term("in", "cookie")),
	}
}

// parameterObject is the Parameter Object.
func parameterObject() Object {
	return Object{
		Kind: Parameter, Name: "Parameter Object", Extensible: true, Referenceable: Always(),
		Fields: parameterFields(), Rules: parameterRules(),
	}
}

// parameterFields are the fields of the Parameter Object.
func parameterFields() []Field {
	cite := sectioned("Parameter Object")
	where := []Value{val("query"), valFrom("querystring", V32), val("header"), val("path"), val("cookie")}
	return []Field{
		field("name", String, cite(V30, "**REQUIRED**. The name of the parameter.")).required(Always()),
		field("in", String, cite(V30, "**REQUIRED**. The location of the parameter.")).required(Always()).admits(where...),
		field("description", String, cite(V30, "A brief description of the parameter.")),
		field("required", Boolean, cite(V30, "Determines whether this parameter is mandatory.")),
		field("deprecated", Boolean, cite(V30, "Specifies that a parameter is deprecated and SHOULD be transitioned out of usage.")),
		field("allowEmptyValue", Boolean, cite(V30, "If `true`, clients MAY pass a zero-length string value in place of parameters")),
		field("style", String, cite(V30, "Describes how the parameter value will be serialized depending on the type of the parameter value.")).
			admits(styleValues()...),
		field("explode", Boolean, cite(V30, "When this is true, parameter values of type `array` or `object` generate separate parameters")),
		field("allowReserved", Boolean, cite(V30, "When this is true, parameter values are serialized using reserved expansion")),
		objectOf("schema", Schema, cite(V30, "The schema defining the type used for the parameter.")),
		field("example", AnyShapeUnchecked, cite(V30, "Example of the parameter's potential value; see")),
		mapOf("examples", Example, cite(V30, "Examples of the parameter's potential value; see")),
		mapOf("content", MediaType, cite(V30, "A map containing the representations for the parameter.")).
			keyed(MediaTypeKey, cite(V30, "The key is the media type and the value describes it.")),
	}
}

// parameterRules are the rules of the Parameter Object.
func parameterRules() []Rule {
	cite := sectioned("Parameter Object")
	path := when(term("in", "path"))
	writes := when(writing("content"), term("in", "query", "header", "path", "cookie"))
	return []Rule{
		exactlyOne(Always(), fields("schema", "content"),
			cite(V30, "Parameter Objects MUST include either a `content` field or a `schema` field, but not both.")),
		exclusive(Always(), fields("example", "examples"),
			cite(V30, "The `example` and `examples` fields are mutually exclusive")),
		count(Always(), Must, "content", 1, cite(V30, "The map MUST only contain one entry.")),
		requiredWhen(Always(), "required", path,
			cite(V30, "this field is **REQUIRED** and its value MUST be `true`.")),
		ruleRequiringFieldValue(Always(), "required", "true", path,
			cite(V30, "this field is **REQUIRED** and its value MUST be `true`.")),
		syntax(Always(), "name", Token, when(term("in", "header")),
			cite(V30, "Note that [RFC7230](https://tools.ietf.org/html/rfc7230#section-3.2) states header names are case insensitive."),
			cite(V32, "Note that [RFC9110](https://www.rfc-editor.org/rfc/rfc9110.html#section-5.1) states header names are case-insensitive.")),
		syntax(Always(), "name", Token, when(term("in", "cookie")),
			cite(V30, "cookie - Used to pass a specific cookie value to the API."),
			cite(V32, "Analogous to `form`, but following [[RFC6265]] `Cookie` syntax rules")),
		reserved(Always(), "name", when(term("in", "header")), fields("Accept", "Content-Type", "Authorization"),
			cite(V30, "If `in` is `\"header\"` and the `name` field is `\"Accept\"`, `\"Content-Type\"` or `\"Authorization\"`, the parameter definition SHALL be ignored.")),
		forbiddenWhen(Always(), fields("allowEmptyValue"), when(term("in", "path", "header", "cookie", "querystring")),
			cite(V30, "This field is valid only for `query` parameters.")),
		inapplicable(Always(), "allowEmptyValue",
			when(term("in", "query"), term("style", "spaceDelimited", "pipeDelimited", "deepObject")),
			"only under a style that can write an empty value",
			cite(V30, "and if [behavior is _n/a_ (cannot be serialized)](#style-examples), the value of `allowEmptyValue` SHALL be ignored.")),
		inapplicable(Through(V31), "allowReserved", when(term("in", "path", "header", "cookie")), "to in=query alone",
			cite(V30, "This field only applies to parameters with an `in` value of `query`.")),
		inapplicable(From(V32), "allowReserved", when(term("in", "header")), "only where the value is percent-encoded",
			cite(V32, "This field only applies to `in` and `style` values that automatically percent-encode.")),
		inapplicable(From(V32), "allowReserved", when(term("in", "cookie"), term("style", "cookie")),
			"only where the value is percent-encoded",
			cite(V32, "This field only applies to `in` and `style` values that automatically percent-encode.")),
		forbiddenWhen(From(V32), fields("schema"), when(term("in", "querystring")),
			cite(V32, "These fields MUST NOT be used with `in: \"querystring\"`.")),
		misplaced(From(V32), fields("style", "explode", "allowReserved"), when(term("in", "querystring")),
			cite(V32, "These fields MUST NOT be used with `in: \"querystring\"`.")),
		// in: querystring is the misplaced row's: 3.2 bars the three there.
		besideContent(cite, "parameter", "style", writes), besideContent(cite, "parameter", "explode", writes),
		besideContent(cite, "parameter", "allowReserved", writes),
	}
}

// besideContent returns a rule: name, a field a carrier, a parameter or a
// header, serializes its value with through its schema, has no effect where
// cond, which has the object write content, whose media type serializes it,
// holds, cite citing the object's section.
func besideContent(cite citeFunc, carrier, name string, cond []Term) Rule {
	return inapplicable(Always(), name, cond, "to a "+carrier+" serialized through its schema",
		cite(V30, "For simpler scenarios, a [`schema`](#parameter-schema) and [`style`](#parameter-style) can describe the structure and syntax of the parameter."),
		cite(V31, "Fixed Fields for use with `schema`"))
}

// headerObject is the Header Object.
func headerObject() Object {
	cite := sectioned("Header Object")
	return Object{
		Kind: Header, Name: "Header Object", Extensible: true, Referenceable: Always(),
		Fields: []Field{
			field("description", String, cite(V30, "A brief description of the header.")),
			field("required", Boolean, cite(V30, "Determines whether this header is mandatory.")),
			field("deprecated", Boolean, cite(V30, "Specifies that the header is deprecated and SHOULD be transitioned out of usage.")),
			field("style", String, cite(V30, "Describes how the header value will be serialized.")).admits(val("simple")),
			field("explode", Boolean, cite(V30, "When this is true, header values of type `array` or `object` generate a single header")),
			objectOf("schema", Schema, cite(V30, "The schema defining the type used for the header.")),
			field("example", AnyShapeUnchecked, cite(V30, "Example of the header's potential value; see")),
			mapOf("examples", Example, cite(V30, "Examples of the header's potential value; see")),
			mapOf("content", MediaType, cite(V30, "A map containing the representations for the header.")).
				keyed(MediaTypeKey, cite(V30, "The key is the media type and the value describes it.")),
		},
		Rules: []Rule{
			exclusive(Always(), fields("schema", "content"),
				cite(V30, "including determining its serialization strategy based on whether `schema` or `content` is present")),
			exclusive(Always(), fields("example", "examples"),
				cite(V30, "The `example` and `examples` fields are mutually exclusive")),
			count(Always(), Must, "content", 1, cite(V30, "The map MUST only contain one entry.")),
			// Each is a key the Header Object does not define, which the engine
			// reports as an unknown key where it is written (walker.unknown) and the
			// annotation census keeps verbatim, so the rule draws no second finding.
			forbiddenWhen(Always(), fields("name", "in"), nil,
				cite(V30, "`name` MUST NOT be specified, it is given in the corresponding `headers` map.")).owned(ownerAnnotation),
			forbiddenWhen(Through(V31), fields("allowEmptyValue", "allowReserved"), nil,
				cite(V30, "This means that `allowEmptyValue` and `allowReserved` MUST NOT be used")).owned(ownerAnnotation),
			forbiddenWhen(From(V32), fields("allowEmptyValue"), nil,
				cite(V32, "This means that `allowEmptyValue` MUST NOT be used")).owned(ownerAnnotation),
			besideContent(cite, "header", "style", when(writing("content"))),
			besideContent(cite, "header", "explode", when(writing("content"))),
		},
	}
}

// requestBodyObject is the Request Body Object.
func requestBodyObject() Object {
	cite := sectioned("Request Body Object")
	return Object{
		Kind: RequestBody, Name: "Request Body Object", Extensible: true, Referenceable: Always(),
		Fields: []Field{
			field("description", String, cite(V30, "A brief description of the request body.")),
			mapOf("content", MediaType, cite(V30, "**REQUIRED**. The content of the request body.")).required(Always()).
				keyed(MediaTypeKey, cite(V30, "The key is a media type or media type range")),
			field("required", Boolean, cite(V30, "Determines if the request body is required in the request.")),
		},
		Rules: []Rule{
			count(From(V31), Should, "content", 0,
				cite(V31, "The map SHOULD have at least one entry; if it does not, the behavior is implementation-defined.")).
				owned(ownerLoad),
		},
	}
}

// mediaTypeObject is the Media Type Object.
func mediaTypeObject() Object {
	cite := sectioned("Media Type Object")
	return Object{
		Kind: MediaType, Name: "Media Type Object", Extensible: true, Referenceable: From(V32),
		Fields: []Field{
			// The 3.2.0 text lists no description here; the published 3.2 schema
			// does, and the compiler has always read it from that schema.
			field("description", String, cite(V32, "Each Media Type Object describes content structured in accordance with the media type identified by its key.")).
				during(From(V32)),
			objectOf("schema", Schema, cite(V30, "The schema defining the content of the request, response, parameter, or header.")),
			objectOf("itemSchema", Schema, cite(V32, "A schema describing each item within a [sequential media type]")).during(From(V32)),
			field("example", AnyShapeUnchecked, cite(V30, "Example of the media type; see")),
			mapOf("examples", Example, cite(V30, "Examples of the media type; see")),
			mapOf("encoding", Encoding, cite(V30, "A map between a property name and its encoding information")),
			listOf("prefixEncoding", Encoding, cite(V32, "An array of positional encoding information")).during(From(V32)),
			objectOf("itemEncoding", Encoding, cite(V32, "A single Encoding Object that provides encoding information for multiple array items")).
				during(From(V32)),
		},
		Rules: append(mediaTypeRules(cite), encodingExclusions(cite, V32,
			"This field MUST NOT be present if `prefixEncoding` or `itemEncoding` are present.")...),
	}
}

// mediaTypeRules are the rules of the Media Type Object beside its encodings'
// exclusions.
func mediaTypeRules(cite citeFunc) []Rule {
	// What an encoding is written for, the specification says it SHALL only
	// apply to, so one written elsewhere has no effect, a warning.
	applies := code(Always(), "encoding-applies", "",
		cite(V30, "The `encoding` field SHALL only apply to [Request Body Objects](#request-body-object), and only when the media type is `multipart` or `application/x-www-form-urlencoded`."),
		cite(V32, "The `encoding` field SHALL only apply when the media type is `multipart` or `application/x-www-form-urlencoded`."),
		cite(V32, "The `prefixEncoding` field SHALL only apply when the media type is `multipart`."))
	applies.Level = Should
	// Whether an encoding key names a property needs the body's schema read
	// through its references and compositions, which the operation package's
	// part walk does; a warning, as 3.2 gives such an entry no effect.
	keys := code(Always(), "encoding-keys", ownerOperation,
		cite(V30, "The key, being the property name, MUST exist in the schema as a property."),
		sectioned("Encoding By Name")(V32, "each key under the field MUST exist as a property"))
	keys.Level = Should
	return []Rule{
		exclusive(Always(), fields("example", "examples"),
			cite(V30, "The `example` and `examples` fields are mutually exclusive")),
		applies,
		keys,
	}
}

// encodingExclusions are the rules that keep an object's encoding by name from
// being written beside its encoding by position.
func encodingExclusions(cite citeFunc, minor Minor, sentence string) []Rule {
	return []Rule{
		exclusive(From(minor), fields("encoding", "prefixEncoding"), cite(minor, sentence)),
		exclusive(From(minor), fields("encoding", "itemEncoding"), cite(minor, sentence)),
	}
}

// encodingObject is the Encoding Object.
func encodingObject() Object {
	cite := sectioned("Encoding Object")
	query := []Value{val("form"), val("spaceDelimited"), val("pipeDelimited"), val("deepObject")}
	return Object{
		Kind: Encoding, Name: "Encoding Object", Extensible: true,
		Fields: []Field{
			field("contentType", String, cite(V30, "The `Content-Type` for encoding a specific property."),
				cite(V30, "The value is a comma-separated list, each element of which is either a specific media type")).
				formatted(MediaRanges).nonEmpty(Always()),
			mapOf("headers", Header, cite(V30, "A map allowing additional information to be provided as headers.")).
				keyed(FieldName, cite(V30, "A map allowing additional information to be provided as headers.")).
				within("multipart/*", Always(),
					cite(V30, "This field SHALL be ignored if the request body media type is not a `multipart`."),
					cite(V32, "This field SHALL be ignored if the media type is not a `multipart`.")),
			mapOf("encoding", Encoding, cite(V32, "Applies nested Encoding Objects in the same manner as the")).during(From(V32)),
			listOf("prefixEncoding", Encoding, cite(V32, "Applies nested Encoding Objects in the same manner as the")).during(From(V32)),
			objectOf("itemEncoding", Encoding, cite(V32, "Applies nested Encoding Objects in the same manner as the")).during(From(V32)),
			arranging(field("style", String, cite(V30, "Describes how a specific property value will be serialized depending on its type.")).
				admits(query...), cite),
			arranging(field("explode", Boolean, cite(V30, "When this is true, property values of type `array` or `object` generate separate parameters")), cite),
			arranging(field("allowReserved", Boolean, cite(V30, "When this is true, parameter values are serialized using reserved expansion")), cite),
		},
		// The nested fields apply "in the same manner" as the Media Type Object's,
		// whose text bars writing them together: a reading by analogy, so a
		// warning.
		Rules: append(softened(encodingExclusions(cite, V32, "Applies nested Encoding Objects in the same manner as the")),
			reserved(Always(), "headers", nil, fields("Content-Type"),
				cite(V30, "`Content-Type` is described separately and SHALL be ignored in this section."))),
		Defaults: contentTypeDefaults(cite),
	}
}

// arranging returns specField, one of the Encoding Object's RFC6570-style
// fields, with the media types under which it takes effect, replacing the
// contentType: a form body at every minor, and a multipart/form-data body from
// 3.1.
func arranging(specField Field, cite citeFunc) Field {
	return specField.
		within("application/x-www-form-urlencoded", Always(),
			cite(V30, "This field SHALL be ignored if the request body media type is not `application/x-www-form-urlencoded`."),
			cite(V30, "The value of `contentType`, whether it is explicitly defined or has the default value, is to be ignored"),
			cite(V31, "If a value is explicitly defined, then the value of [`contentType`](#encoding-content-type) (implicit or explicit) SHALL be ignored.")).
		within("multipart/form-data", From(V31),
			cite(V31, "This field SHALL be ignored if the request body media type is not `application/x-www-form-urlencoded` or `multipart/form-data`."),
			cite(V32, "This field SHALL be ignored if the media type is not `application/x-www-form-urlencoded` or `multipart/form-data`."))
}

// contentTypeDefaults are the contentType a part takes where its Encoding
// Object writes none, by what the value it applies to is. 3.0's rows key a
// string on its format and 3.1's on its contentEncoding. 3.0's table has no
// row for a schema writing no type, and 3.0's and 3.1's none for an array
// inside the array an encoding applies to, whose items' row is read instead.
// Raw bytes, which every minor's lowering reads a string of format binary as,
// take the row for raw binary.
func contentTypeDefaults(cite citeFunc) []Default {
	const (
		defaultsHeading = "The default values for `contentType` are as follows"
		octet           = "application/octet-stream"
		text            = "text/plain"
	)
	noEffect := sectioned("Considerations for File Uploads")(V31,
		"the `format` keyword has no effect on the content-encoding of the schema in OAS 3.1")
	return []Default{
		contentTypeDefault(DefaultUntyped, octet, From(V31), cite(V31, defaultsHeading)),
		contentTypeDefault(DefaultRawBinary, octet, Always(), cite(V30, defaultsHeading),
			sectioned("Example: Basic Multipart Form")(V31, "default for string with binary format is `application/octet-stream`"),
			sectioned("Working with Binary Data")(V32, "**raw binary** is used where unencoded binary data is allowed")),
		contentTypeDefault(DefaultByteFormat, octet, Only(V30), cite(V30, defaultsHeading)),
		contentTypeDefault(DefaultByteFormat, text, From(V31), noEffect, cite(V32, defaultsHeading)),
		contentTypeDefault(DefaultEncodedByteFormat, octet, Always(), cite(V30, defaultsHeading), cite(V31, defaultsHeading)),
		contentTypeDefault(DefaultContentEncoded, text, Only(V30), cite(V30, defaultsHeading)),
		contentTypeDefault(DefaultContentEncoded, octet, From(V31), cite(V31, defaultsHeading)),
		contentTypeDefault(DefaultString, text, Always(), cite(V30, defaultsHeading)),
		contentTypeDefault(DefaultScalar, text, Always(), cite(V30, defaultsHeading)),
		contentTypeDefault(DefaultObject, "application/json", Always(), cite(V30, defaultsHeading)),
		contentTypeDefault(DefaultNestedArray, "application/json", From(V32),
			cite(V32, "Therefore the `array` row in this table applies only to array values inside of a top-level array when encoding by name.")),
	}
}

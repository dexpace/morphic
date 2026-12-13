// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package specrules

import "slices"

// schemaObjects returns the Schema Object and the objects only it holds.
func schemaObjects() []Object {
	return []Object{schemaObject(), discriminatorObject(), xmlObject()}
}

// schemaObject is the Schema Object: the fields OpenAPI defines on it and the
// JSON Schema keywords of the dialect it declares (schemaKeywords). From 3.1
// true and false are schemas, and a $ref is a keyword. In 3.0 a $ref makes the
// mapping a Reference Object, whose siblings OpenAPI ignores, but the schema
// lowering applies them as 3.1 does, each read as 3.0 defines it, so they are
// held to 3.0's keywords as written, the $ref among them, and each is warned of
// as a later minor's construct (RefSiblings, GitHub #871).
func schemaObject() Object {
	cite := sectioned("Schema Object")
	nullable := cite(V30, "This keyword only takes effect if `type` is explicitly defined within the same Schema Object.")
	// A nullable the specification gives no effect is written to no purpose,
	// which its version still reads, so a finding is a warning.
	applies := code(Only(V30), "nullable-applies", "", nullable)
	applies.Level = Should
	own := []Field{
		field("nullable", Boolean, nullable).during(Only(V30)),
		objectOf("discriminator", Discriminator, cite(V30, "Adds support for polymorphism.")),
		objectOf("xml", XML, cite(V30, "This MAY be used only on property schemas.")),
		objectOf("externalDocs", ExternalDocs, cite(V30, "Additional external documentation for this schema.")),
		field("example", AnyShapeUnchecked, cite(V30, "A free-form field to include an example of an instance for this schema.")),
	}
	return Object{
		Kind: Schema, Name: "Schema Object", Extensible: true, Boolean: From(V31), RefSiblings: From(V31),
		Fields: slices.Concat(own, schemaKeywords()),
		Rules: append([]Rule{
			ruleRequiringFieldValue(Only(V30), "writeOnly", "false", when(term("readOnly", "true")),
				cite(V30, "A property MUST NOT be marked as both `readOnly` and `writeOnly` being `true`.")),
			requiredWhen(Only(V30), "items", when(term("type", "array")),
				cite(V30, "`items` MUST be present if `type` is `\"array\"`.")).owned(ownerSchema),
			applies,
		}, keywordRules()...),
	}
}

// discriminatorObject is the Discriminator Object.
func discriminatorObject() Object {
	cite := sectioned("Discriminator Object")
	return Object{
		Kind: Discriminator, Name: "Discriminator Object", Extensible: true,
		Fields: []Field{
			field("propertyName", String, cite(V30, "**REQUIRED**. The name of the property in the payload that will hold the discriminating value."),
				cite(V32, "**REQUIRED**. The name of the discriminating property in the payload that will hold the discriminating value.")).
				required(Always()),
			field("mapping", StringMap, cite(V30, "An object to hold mappings between payload values and schema names or URI references.")),
			field("defaultMapping", String, cite(V32, "The schema name or URI reference to a schema that is expected to validate the structure of the model")).
				during(From(V32)),
		},
	}
}

// xmlObject is the XML Object.
func xmlObject() Object {
	cite := sectioned("XML Object")
	nodeTypes := vals("element", "attribute", "text", "cdata", "none")
	present := "If `nodeType` is present, this field MUST NOT be present."
	return Object{
		Kind: XML, Name: "XML Object", Extensible: true,
		Fields: []Field{
			field("nodeType", String, cite(V32, "One of `element`, `attribute`, `text`, `cdata`, or `none`")).
				during(From(V32)).admits(nodeTypes...),
			field("name", String, cite(V30, "Replaces the name of the element/attribute used for the described schema property."),
				cite(V32, "Sets the name of the element/attribute corresponding to the schema")),
			field("namespace", String, cite(V30, "Value MUST be in the form of a non-relative URI.")).formatted(AbsoluteURI),
			field("prefix", String, cite(V30, "The prefix to be used for the [name](#xml-name).")),
			field("attribute", Boolean, cite(V30, "Declares whether the property definition translates to an attribute instead of an element.")),
			field("wrapped", Boolean, cite(V30, "MAY be used only for an array definition.")),
		},
		Rules: []Rule{
			exclusive(From(V32), fields("nodeType", "attribute"), cite(V32, present)),
			exclusive(From(V32), fields("nodeType", "wrapped"), cite(V32, present)),
		},
	}
}

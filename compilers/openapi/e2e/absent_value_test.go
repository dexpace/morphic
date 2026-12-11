// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// entryDialect is a dialect whose `required` must hold an entry: the
// document's version and the jsonSchemaDialect it names ("" for its default).
type entryDialect struct{ name, version, dialect string }

// entryDialects are OpenAPI 3.0's dialect and draft 4's.
var entryDialects = []entryDialect{
	{"3.0", "3.0.3", ""},
	{"draft-04", "3.1.0", "http://json-schema.org/draft-04/schema#"},
}

// inDialect returns src, a document, naming dialect as its jsonSchemaDialect,
// or src itself for "".
func inDialect(src, dialect string) string {
	if dialect == "" {
		return src
	}
	head, rest, found := strings.Cut(src, "\n")
	if !found {
		return src
	}
	return head + "\njsonSchemaDialect: '" + dialect + "'\n" + rest
}

// TestAbsentValue_AnEmptyRequiredIsRefusedWhereTheDialectRequiresAnEntry holds
// the edge of the reading: OpenAPI 3.0 and draft 4 require `required` to hold
// an entry, so an empty one is no absent value there but the document's error,
// at the keyword, under either spelling of the dialect.
func TestAbsentValue_AnEmptyRequiredIsRefusedWhereTheDialectRequiresAnEntry(t *testing.T) {
	t.Parallel()
	for _, family := range entryDialects {
		_, diags := parseFull(t, inDialect(admissionSpec(family.version, "", "R: {type: object, required: []}"),
			family.dialect))
		assert.Equal(t, []ir.Severity{ir.SeverityError},
			diagsAt(diags, "openapi/validation/validation-entry-count", "/components/schemas/R/required"), family.name)
	}
}

// TestAbsentValue_AnyOtherValueSaysSomething holds the limit of the reading:
// an applicator at its default, a nullable where the dialect defines no such
// keyword, an empty format, whose value is collected, and a floor above 0 each
// say something beside the $ref, so the position holds a node of its own.
func TestAbsentValue_AnyOtherValueSaysSomething(t *testing.T) {
	t.Parallel()
	obj := "Obj: {type: object, properties: {a: {type: string}}}"
	for _, keyword := range []string{"additionalProperties: true", "nullable: false", "format: ''", "minProperties: 1"} {
		doc, _ := parseVerified(t, conjunctionSpec("3.1.0", "{allOf: [{$ref: '#/components/schemas/Obj'}], "+keyword+"}", obj))
		for _, at := range conjunctionPositions {
			assert.NotEqual(t, componentID("Obj"), usedAt(t, doc, at), "%s says something at %s", keyword, at)
		}
	}
}

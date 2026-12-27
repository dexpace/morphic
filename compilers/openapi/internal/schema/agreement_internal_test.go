// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"strings"
	"testing"

	"github.com/speakeasy-api/openapi/jsonschema/oas3"
	"github.com/speakeasy-api/openapi/marshaller"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestBoundOf_FillsAFieldForEveryValueBound holds boundOf to
// valueConstraintKeywords: each keyword the constraint reader fills a field for
// projects a field of a full reading, so a keyword the list gains and the
// switch lacks agrees with nothing it should intersect, and anything else
// projects none.
func TestBoundOf_FillsAFieldForEveryValueBound(t *testing.T) {
	t.Parallel()
	full := &ir.Constraints{
		Min: new(ir.DecimalLiteral("1")), ExclusiveMin: new(ir.DecimalLiteral("1")), Max: new(ir.DecimalLiteral("9")),
		ExclusiveMax: new(ir.DecimalLiteral("9")), MultipleOf: new(ir.DecimalLiteral("2")), MinLength: new(int64(1)),
		MaxLength: new(int64(9)), MinProperties: new(int64(1)), MaxProperties: new(int64(9)), Pattern: "^a$",
	}
	for _, keyword := range valueConstraintKeywords {
		assert.NotEqual(t, ir.Constraints{}, boundOf(keyword, full), keyword)
	}
	assert.Equal(t, ir.Constraints{}, boundOf("title", full), "a keyword that is no value bound fills nothing")
	assert.Equal(t, ir.Constraints{}, boundOf("maxLength", nil), "nor does a reading of nothing")
}

// TestAgreement_ReadsABoundInTheDialectOfItsSchemas pins the dialect the
// conjuncts of a value bound are read in. A numeric exclusiveMinimum is a bound
// from 3.1 on, so two conjuncts of one intersect; in 3.0 it is no bound of the
// dialect, which the load phase reports and the lowering drops, so the
// conjuncts state nothing, and part no conjunct however they write it.
func TestAgreement_ReadsABoundInTheDialectOfItsSchemas(t *testing.T) {
	t.Parallel()
	conjunct := func(text string) *oas3.Schema {
		jsonSchema := &oas3.JSONSchema[oas3.Referenceable]{}
		valErrs, err := marshaller.Unmarshal(t.Context(), strings.NewReader(text), jsonSchema)
		require.NoError(t, err)
		require.Empty(t, valErrs, "the fixture parses cleanly")
		return jsonSchema.GetSchema()
	}
	for version, intersection := range map[string]*ir.Constraints{"3.0.3": nil, "3.1.0": {ExclusiveMin: new(ir.DecimalLiteral("6"))}} {
		lowerer, _ := LoweredFor(t, openapitest.ComponentSpecVer(version, "    A: {type: string}\n"))
		entryAgreement := newAgreement(lowerer.Ctx)
		entryAgreement.write(StandaloneSchema(conjunct("{exclusiveMinimum: 5}")))
		entryAgreement.write(StandaloneSchema(conjunct("{exclusiveMinimum: 6}")))
		assert.Equal(t, intersection, entryAgreement.bounds["exclusiveMinimum"].intersection, version)
		assert.False(t, entryAgreement.apart("exclusiveMinimum"), version)
	}
}

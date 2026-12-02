// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// restatedTree is doc's types as their JSON encodes them, with the code and
// pointer of each finding, sorted: what a restating conjunct must leave as
// its twin without it does.
func restatedTree(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) string {
	t.Helper()
	findings := make([]string, 0, len(diags))
	for _, d := range diags {
		findings = append(findings, d.Code+" "+string(d.Provenance.Pointer))
	}
	slices.Sort(findings)
	raw, err := json.Marshal(doc.Types, json.Deterministic(true))
	require.NoError(t, err)
	return string(raw) + "\n" + strings.Join(findings, "\n")
}

// TestRestatedConjunct_ATypeSayingMoreIsAConjunct holds the limit of that
// reading: a type naming null beside the referent's kinds, and one naming a
// kind a referent admits only by the kind-inference policy, each say something,
// so the position composes a Model of its own. That Model holds nothing but its
// Base, so it exists only where a carrier holds the position, whose own node
// the carrier's keywords never fill, or where the use admits null, as the
// nullable-inference policy reads the type naming null beside the one
// reference, and elsewhere the position lowers as its bare $ref does
// (docs/compilers/openapi.md#allof-classification).
func TestRestatedConjunct_ATypeSayingMoreIsAConjunct(t *testing.T) {
	t.Parallel()
	targets := []string{"Obj: {type: object, properties: {a: {type: string}}}", "Untyped: {properties: {a: {type: string}}}"}
	for referent, schema := range map[string]string{
		"Obj":     "{allOf: [{$ref: '#/components/schemas/Obj'}], type: [object, 'null']}",
		"Untyped": "{allOf: [{$ref: '#/components/schemas/Untyped'}], type: object}",
	} {
		doc, _ := parseVerified(t, conjunctionSpec("3.1.0", schema, targets...))
		for _, at := range conjunctionPositions[1:] {
			carried := strings.Contains(string(at), "/properties/") || strings.Contains(string(at), "/parameters/")
			widened := referent == "Obj"
			assert.Equal(t, !carried && !widened, componentID(referent) == usedAt(t, doc, at), "%s at %s", schema, at)
		}
	}
}

// TestRestatedConjunct_AnEntryKeywordRestatingTheReferentsSaysNothing holds
// that an entry's keyword beside a $ref principal restating the referent's
// same keyword, its own $ref there resolved once, says nothing: every key it
// writes the referent's writes alike, and the referent's others are notes or
// extensions. So it is neither kept nor reported, while one writing what the
// referent's does not is kept (docs/compilers/openapi.md#allof-refinement).
func TestRestatedConjunct_AnEntryKeywordRestatingTheReferentsSaysNothing(t *testing.T) {
	t.Parallel()
	doc, diags := parseVerified(t, admissionSpec("3.0.3", "",
		"Flag: {description: d, type: string, example: a, x-auditable: true}",
		"Flags: {type: array, items: {$ref: '#/components/schemas/Flag'}}",
		"Same: {type: object, properties: {p: {allOf: [{$ref: '#/components/schemas/Flags'}, "+
			"{type: array, items: {type: string, x-auditable: true}}]}}}",
		"More: {type: object, properties: {p: {allOf: [{$ref: '#/components/schemas/Flags'}, "+
			"{type: array, items: {type: string, minLength: 1}}]}}}",
	))
	same, more := keptUnder(doc, "/components/schemas/Same"), keptUnder(doc, "/components/schemas/More")
	assert.Empty(t, same, "a restated items is kept nowhere")
	assert.Contains(t, more, jsontext.Pointer("/components/schemas/More/properties/p/allOf/1/items"), "an items saying more is kept")
	for _, d := range diags {
		assert.False(t, strings.HasPrefix(string(d.Provenance.Pointer), "/components/schemas/Same/"), "Same reports nothing: %s", d.Message)
	}
}

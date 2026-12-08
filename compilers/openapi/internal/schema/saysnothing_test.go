// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

// keysSayingNothing are keys that say nothing of an instance: identifiers and
// meta keywords in each spelling, an anchor, a comment and a keyword written as
// left out.
var keysSayingNothing = []string{
	"$id: 'https://example.com/e'", "id: e", "$schema: 'https://json-schema.org/draft/2020-12/schema'", "$anchor: e",
	"$comment: e", "enum: null",
}

// saysNothingRows are schemas each reader of keys saying nothing reads, each
// written with %s where a key saying nothing may sit: an allOf too long to
// read whole, which cuts its reading (writesPastKinds); an entry of notes
// beside an empty enum (writesNotesOnly); a body beside a union
// (writesBesideUnion); and a union of value sets (writesValueSetOnly).
func saysNothingRows() map[string]string {
	long := make([]string, 0, 65)
	long = append(long, "{type: string, minLength: 1}", "{type: string, %s}")
	for range 63 {
		long = append(long, "{type: string}")
	}
	return map[string]string{
		"Cut":      "{allOf: [" + strings.Join(long, ", ") + "]}",
		"Notes":    "{allOf: [{enum: []}, {const: a}, {description: d, %s}]}",
		"Body":     "{allOf: [{$ref: '#/components/schemas/B'}], %s, oneOf: [{format: uuid}, {format: date}]}",
		"ValueSet": "{type: string, enum: [a, b, c], oneOf: [{const: a, %s}, {const: b}]}",
	}
}

// TestKeysSayingNothing_LowerAsWithout holds each reader of keys saying
// nothing to one reading: each row lowers alike with a key saying nothing
// written where it may sit and without it, but for the identifier kept
// as no part of a type. A $id beside the body's $ref is left out, as it
// moves the base that $ref resolves against.
func TestKeysSayingNothing_LowerAsWithout(t *testing.T) {
	t.Parallel()
	for name, row := range saysNothingRows() {
		for _, key := range keysSayingNothing {
			if name == "Body" && strings.HasPrefix(key, "$id") {
				continue
			}
			src := "    B: {type: string}\n" +
				"    Plain: " + strings.Replace(strings.Replace(row, ", %s", "", 1), "%s, ", "", 1) + "\n" +
				"    Marked: " + strings.Replace(row, "%s", key, 1) + "\n"
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", src))
			label := name + " with " + key
			assert.Equal(t, viewSayingNothing(typeByName(doc, "Plain")), viewSayingNothing(typeByName(doc, "Marked")), label)
			assert.Equal(t, withoutIdentifiers(findingsBeneath(diags, "/components/schemas/Plain")),
				withoutIdentifiers(findingsBeneath(diags, "/components/schemas/Marked")), label)
		}
	}
}

// viewSayingNothing is valueSetView of node with its kind's facts beside, the
// keys it keeps for an identifier aside.
func viewSayingNothing(node ir.TypeDef) map[string]any {
	view := valueSetView(node)
	kept := view["kept"].(map[string]ir.UnmodeledReason)
	for key := range kept {
		if strings.HasPrefix(key, "openapi:$id") || strings.HasPrefix(key, "openapi:id") || strings.HasPrefix(key, "openapi:$schema") {
			delete(kept, key)
		}
	}
	switch typed := node.(type) {
	case *ir.Scalar:
		view["base"], view["bounds"] = typed.Base, typed.Constraints
	case *ir.Union:
		view["variants"] = len(typed.Variants)
	case *ir.Primitive, *ir.Model, *ir.Enum, *ir.List, *ir.MapT, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return view
}

// withoutIdentifiers is findings less what keeping an identifier reports and
// what validating the document reports of a key written as left out.
func withoutIdentifiers(findings []string) []string {
	var out []string
	for _, finding := range findings {
		if !strings.Contains(finding, "$id") && !strings.Contains(finding, "/id") && !strings.Contains(finding, "$schema") &&
			!strings.Contains(finding, "openapi/validation/") {
			out = append(out, finding)
		}
	}
	return out
}

// TestKeysSayingNothing_ReadAlikeOnAHopAndAReferent holds the readers of a
// hop of a reference chain (saysNothingBeside) and of a mapping restating a
// referent's (restates) to the one reading: a self-reference beside an entry
// writing only a key saying nothing is the loop it is beside an empty entry,
// and an entry restating the items of a referent writing such a key beside
// them restates them still. The loop is read with the keys a hop reads as
// saying nothing: an anchor, a comment and a key written as left out.
func TestKeysSayingNothing_ReadAlikeOnAHopAndAReferent(t *testing.T) {
	t.Parallel()
	for _, key := range keysSayingNothing {
		src := "    LoopPlain: {allOf: [{$ref: '#/components/schemas/LoopPlain'}, {}]}\n" +
			"    RefPlain: {type: array, items: {type: string}}\n" +
			"    RefMarked: {type: array, items: {type: string, " + key + "}}\n" +
			"    RestatesPlain: {allOf: [{$ref: '#/components/schemas/RefPlain'}, {items: {type: string}}]}\n" +
			"    RestatesMarked: {allOf: [{$ref: '#/components/schemas/RefMarked'}, {items: {type: string}}]}\n"
		loop := key == "$anchor: e" || key == "$comment: e" || key == "enum: null"
		if loop {
			src += "    LoopMarked: {allOf: [{$ref: '#/components/schemas/LoopMarked'}, {" + key + "}]}\n"
		}
		doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", src))
		if loop {
			assert.Equal(t, viewSayingNothing(typeByName(doc, "LoopPlain")), viewSayingNothing(typeByName(doc, "LoopMarked")), "loop with %s", key)
			assert.Equal(t, withoutIdentifiers(findingsBeneath(diags, "/components/schemas/LoopPlain")),
				withoutIdentifiers(findingsBeneath(diags, "/components/schemas/LoopMarked")), "loop with %s", key)
		}
		plain, marked := viewSayingNothing(typeByName(doc, "RestatesPlain")), viewSayingNothing(typeByName(doc, "RestatesMarked"))
		delete(plain, "base")
		delete(marked, "base")
		assert.Equal(t, plain, marked, "restating items beside %s", key)
		assert.Equal(t, withoutIdentifiers(findingsBeneath(diags, "/components/schemas/RestatesPlain")),
			withoutIdentifiers(findingsBeneath(diags, "/components/schemas/RestatesMarked")),
			"restating items beside %s", key)
	}
}

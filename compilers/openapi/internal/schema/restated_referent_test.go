// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// restatedTargets are list targets an entry's items is written beside: each
// list's items a $ref to an element, the element written plainly, with a note
// beside it, with another extension, with a bound, with a keyword written as
// left out, with an anchor or an identifier, or naming nothing.
const restatedTargets = `    Flag: {type: string, x-auditable: true}
    Noted: {type: string, x-auditable: true, description: a flag}
    Extended: {type: string, x-auditable: true, x-other: 1}
    Short: {type: string, x-auditable: true, maxLength: 3}
    Unbounded: {type: string, x-auditable: true, minLength: 0, readOnly: false, uniqueItems: false}
    Flags: {type: array, items: {$ref: '#/components/schemas/Flag'}}
    NotedFlags: {type: array, items: {$ref: '#/components/schemas/Noted'}}
    ExtendedFlags: {type: array, items: {$ref: '#/components/schemas/Extended'}}
    ShortFlags: {type: array, items: {$ref: '#/components/schemas/Short'}}
    UnboundedFlags: {type: array, items: {$ref: '#/components/schemas/Unbounded'}}
    GhostFlags: {type: array, items: {$ref: '#/components/schemas/Missing'}}
    Anchored: {type: string, x-auditable: true, $anchor: flag}
    Identified: {type: string, x-auditable: true, $id: 'https://example.com/flag'}
    AnchoredFlags: {type: array, items: {$ref: '#/components/schemas/Anchored'}}
    IdentifiedFlags: {type: array, items: {$ref: '#/components/schemas/Identified'}}
`

// TestRestatedReferent_AnEntryRestatingTheReferentsKeywordSaysNothing pins an
// entry's items beside a $ref principal compared with the referent's items,
// its own $ref resolved once: where the referent's element writes each key the
// entry's does alike, and otherwise notes and extensions alone, the entry says
// nothing and the property keeps and reports nothing, a key either side writes
// as the keyword left out saying nothing; where either writes a bound the
// other lacks, or the referent's $ref names nothing, the entry is kept. A $ref
// naming nothing cuts no read, so none of them is a Model.
func TestRestatedReferent_AnEntryRestatingTheReferentsKeywordSaysNothing(t *testing.T) {
	t.Parallel()
	const entry = "{type: string, x-auditable: true}"
	const unbounded = "{type: string, x-auditable: true, minLength: 0, readOnly: false, uniqueItems: false}"
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", restatedTargets+`    Holder:
      type: object
      properties:
        same: {allOf: [{$ref: '#/components/schemas/Flags'}, {items: `+entry+`}]}
        noted: {allOf: [{$ref: '#/components/schemas/NotedFlags'}, {items: `+entry+`}]}
        extended: {allOf: [{$ref: '#/components/schemas/ExtendedFlags'}, {items: `+entry+`}]}
        unboundedTarget: {allOf: [{$ref: '#/components/schemas/UnboundedFlags'}, {items: `+entry+`}]}
        unboundedEntry: {allOf: [{$ref: '#/components/schemas/Flags'}, {items: `+unbounded+`}]}
        unboundedBoth: {allOf: [{$ref: '#/components/schemas/UnboundedFlags'}, {items: `+unbounded+`}]}
        narrower: {allOf: [{$ref: '#/components/schemas/Flags'}, {items: {type: string, x-auditable: true, maxLength: 3}}]}
        wider: {allOf: [{$ref: '#/components/schemas/ShortFlags'}, {items: `+entry+`}]}
        ghost: {allOf: [{$ref: '#/components/schemas/GhostFlags'}, {items: `+entry+`}]}
        anchored: {allOf: [{$ref: '#/components/schemas/AnchoredFlags'}, {items: `+entry+`}]}
        identified: {allOf: [{$ref: '#/components/schemas/IdentifiedFlags'}, {items: `+entry+`}]}
    UnboundedComponent: {allOf: [{$ref: '#/components/schemas/Flags'}, {items: `+unbounded+`}]}
`))
	for wire, kept := range map[string]bool{
		"same": false, "noted": false, "extended": false, "unboundedTarget": false, "unboundedEntry": false, "unboundedBoth": false,
		"narrower": true, "wider": true, "ghost": true, "anchored": false, "identified": false,
	} {
		property := propertyOf(t, doc, "Holder", wire)
		at := "/components/schemas/Holder/properties/" + wire + "/allOf/1"
		if !kept {
			assert.Empty(t, property.Unmodeled, "%s restates its referent's items", wire)
			assert.Empty(t, diagsAtPointer(diags, diag.DegradedConstruct, at), wire)
			continue
		}
		held := property.Unmodeled
		if node, owned := doc.Types[property.Type.Target]; owned && node.Common().Provenance.Pointer == jsontext.Pointer(at[:len(at)-len("/allOf/1")]) {
			held = node.Common().Unmodeled
		}
		assert.Contains(t, held, "openapi:items", "%s says something of its own", wire)
		_, composed := doc.Types[property.Type.Target].(*ir.Model)
		assert.False(t, composed, "%s: the kinds are an array alone, so no Model", wire)
		assert.Len(t, diagsAtPointer(diags, diag.DegradedConstruct, at), 1, wire)
	}
	component := typeByName(doc, "UnboundedComponent")
	require.NotNil(t, component)
	assert.Empty(t, component.Common().Unmodeled, "a component restating its referent keeps nothing")
	assert.Empty(t, diagsAtPointer(diags, diag.DegradedConstruct, "/components/schemas/UnboundedComponent/allOf/1"))
}

// TestRestatedReferent_ACopyInAnotherDocumentRestatesWhereItReadsAlike pins
// the comparison across documents: an entry's items written alike with the
// items of a referent in another document, each read in its own document,
// restate them where the two read alike, by one dialect and with no reference
// landing apart, so the entry is consumed, as in one document.
func TestRestatedReferent_ACopyInAnotherDocumentRestatesWhereItReadsAlike(t *testing.T) {
	t.Parallel()
	doc, diags, _ := compileBeside(t, map[string]string{"other.yaml": openapitest.ComponentSpecVer("3.1.0", restatedTargets)},
		openapitest.ComponentSpecVer("3.1.0", `    Holder:
      type: object
      properties:
        f: {allOf: [{$ref: 'other.yaml#/components/schemas/Flags'}, {items: {type: string, x-auditable: true}}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	assert.NotContains(t, propertyOf(t, doc, "Holder", "f").Unmodeled, "openapi:items")
}

// TestRestatedReferent_TwoRefsReadAgainstDifferentBasesSayDifferently pins
// the other half of reading alike: in one document, an entry's items writing
// the same $ref text as its referent's restates it only where both read the
// $ref against one base. Under H's $id, `#/$defs/E` names H's integer, not the
// string L's names, so H keeps its entry, while K, under L's base, consumes it.
func TestRestatedReferent_TwoRefsReadAgainstDifferentBasesSayDifferently(t *testing.T) {
	t.Parallel()
	const items = "{type: array, items: {type: array, items: {$ref: '#/$defs/E'}}}"
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    L:
      $id: 'https://x.example/l'
      type: array
      items: {type: array, items: {$ref: '#/$defs/E'}, description: d}
      $defs:
        E: {type: string}
        K:
          type: object
          properties:
            p: {allOf: [{$ref: '#'}, `+items+`]}
    H:
      $id: 'https://x.example/h'
      type: object
      properties:
        p: {allOf: [{$ref: 'https://x.example/l'}, `+items+`]}
      $defs: {E: {type: integer}}
    R: {$ref: 'https://x.example/l#/$defs/K'}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Contains(t, propertyOf(t, doc, "H", "p").Unmodeled, "openapi:items", "another base reads another E")
	assert.Len(t, diagsAtPointer(diags, diag.DegradedConstruct, "/components/schemas/H/properties/p/allOf/1"), 1)
	k, ok := doc.Types["type/anonymous/components/schemas/L/$defs/K"].(*ir.Model)
	require.True(t, ok, "K is a model")
	p, ok := openapitest.PropertiesByWire(k.Properties)["p"]
	require.True(t, ok)
	assert.Empty(t, p.Unmodeled, "under one base the entry restates L's items")
	assert.Empty(t, diagsAtPointer(diags, diag.DegradedConstruct, "/components/schemas/L/$defs/K/properties/p/allOf/1"))
}

// TestCensus_AnAbsentValueBesideAKeptKeywordIsNoSecondWriting pins the census
// of what the conjuncts of a kept keyword write: a position writing it at the
// value its dialect equates with its absence writes nothing, so the entry's
// value is the one writing, kept and reported as with the position saying
// nothing.
func TestCensus_AnAbsentValueBesideAKeptKeywordIsNoSecondWriting(t *testing.T) {
	t.Parallel()
	const targets = "    Str: {type: string}\n"
	written, writtenDiags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", targets+
		"    S: {allOf: [{$ref: '#/components/schemas/Str'}, {uniqueItems: true}], uniqueItems: false}\n"))
	sayingNothing, diagsSayingNothing := parseFull(t, openapitest.ComponentSpecVer("3.1.0", targets+
		"    S: {allOf: [{$ref: '#/components/schemas/Str'}, {uniqueItems: true}]}\n"))
	assert.Equal(t, typeByName(sayingNothing, "S").Common().Unmodeled, typeByName(written, "S").Common().Unmodeled)
	assert.Equal(t, openapitest.PointersOf(diagsSayingNothing, diag.DegradedConstruct), openapitest.PointersOf(writtenDiags, diag.DegradedConstruct))
}

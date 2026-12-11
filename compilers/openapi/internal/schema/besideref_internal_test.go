// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
)

// besideRefTargets are the scalars, and the hops over them, the outcome
// cases are written beside: plain primitives, an Encoding carried of a
// target's own and through a restricting hop, a format primitive, values read
// from the text and a hop encoding one, a hop choosing a number as text, one
// naming a type its target excludes, a loop, enums with and without a format
// and a restricting hop, a type list naming null, conjunctions naming one
// scalar kind, content split across them, and an object, a const and
// conjunctions naming no kind, two or an object.
const besideRefTargets = `    S: {type: string}
    I: {type: integer}
    SX: {type: string, format: x-other}
    SU: {type: string, format: uuid}
    I32: {type: integer, format: int32}
    D: {type: string, format: date}
    DT: {type: string, format: date-time}
    N64: {type: string, format: int64}
    EncodedText: {allOf: [{$ref: '#/components/schemas/DT'}], contentEncoding: base64}
    B64: {type: string, contentEncoding: base64}
    FormatLink: {$ref: '#/components/schemas/S', format: x-link}
    ContentLink: {$ref: '#/components/schemas/S', contentEncoding: base64}
    TextLink: {allOf: [{$ref: '#/components/schemas/S'}, {format: int64}]}
    TypedLink: {allOf: [{$ref: '#/components/schemas/S'}], type: integer}
    LoopA: {allOf: [{$ref: '#/components/schemas/LoopB'}], maxLength: 2}
    LoopB: {allOf: [{$ref: '#/components/schemas/LoopA'}], maxLength: 3}
    E: {type: string, enum: [a, b]}
    EF: {type: string, enum: [a, b], format: date}
    EnumLink: {allOf: [{$ref: '#/components/schemas/E'}, {format: email}]}
    Obj: {type: object}
    Const: {type: string, const: a}
    SN: {type: [string, 'null']}
    Conjoined: {allOf: [{type: string}, {maxLength: 3}]}
    ConjoinedText: {allOf: [{type: string}, {format: date-time}]}
    ConjoinedContent: {allOf: [{type: string}, {contentEncoding: base64}, {contentMediaType: text/plain}]}
    ConjoinedFormatMedia: {allOf: [{type: string}, {format: date-time}, {contentMediaType: text/plain}]}
    ConjoinedMediaFormat: {allOf: [{contentMediaType: text/plain}, {format: date-time}, {type: string}]}
    MixedLink: {allOf: [{$ref: '#/components/schemas/S'}, {type: string}, {format: date-time}, {contentMediaType: text/plain}]}
    NoKind: {allOf: [{maxLength: 3}]}
    TwoKinds: {allOf: [{type: string}, {type: integer}]}
    ObjectKind: {allOf: [{type: object}]}
    FalseConjunct: {allOf: [{type: string}, false]}
`

// TestBesideRef_ReadsEachOutcome holds the reading of a format or content
// keyword beside a $ref to a scalar to each outcome its flat twin gives, a
// target read through each hop of its chain, and to none where the chain
// ends on no scalar or the keyword takes no part (keywordBesideRef).
func TestBesideRef_ReadsEachOutcome(t *testing.T) {
	t.Parallel()
	ref := func(name string) string { return "$ref: '#/components/schemas/" + name + "'" }
	uses := map[string]besideRefOutcome{
		"{" + ref("S") + ", format: x-fmt}":                                             besideRefRestricts{},
		"{allOf: [{" + ref("S") + "}, {format: uuid}]}":                                 besideRefConjunctIsPrincipal{},
		"{" + ref("SU") + ", format: uuid}":                                             besideRefRestates{},
		"{" + ref("SX") + ", format: x-other}":                                          besideRefRestates{},
		"{" + ref("I32") + ", format: int64}":                                           besideRefRestates{},
		"{" + ref("SX") + ", format: x-fmt}":                                            besideRefKept{},
		"{" + ref("D") + ", format: date-time}":                                         besideRefKept{},
		"{" + ref("S") + ", contentEncoding: base64}":                                   besideRefRestricts{},
		"{" + ref("B64") + ", contentEncoding: base64}":                                 besideRefRestricts{},
		"{" + ref("SX") + ", contentEncoding: base64}":                                  besideRefKept{},
		"{" + ref("I") + ", contentEncoding: base64}":                                   besideRefNone{},
		"{" + ref("DT") + ", contentEncoding: base64}":                                  besideRefConjunctIsPrincipal{},
		"{" + ref("SU") + ", contentEncoding: base64}":                                  besideRefConjunctIsPrincipal{},
		"{" + ref("N64") + ", contentEncoding: base64}":                                 besideRefConjunctIsPrincipal{},
		"{" + ref("TextLink") + ", contentEncoding: base64}":                            besideRefConjunctIsPrincipal{},
		"{" + ref("DT") + ", contentMediaType: text/plain}":                             besideRefRestricts{},
		"{" + ref("N64") + ", contentMediaType: text/plain}":                            besideRefKept{},
		"{" + ref("EncodedText") + ", contentEncoding: base64}":                         besideRefRestricts{},
		"{" + ref("EncodedText") + ", format: x-fmt}":                                   besideRefKept{},
		"{allOf: [{" + ref("FormatLink") + "}, {format: uuid}]}":                        besideRefConjunctIsPrincipal{},
		"{" + ref("FormatLink") + ", format: x-other}":                                  besideRefKept{},
		"{" + ref("ContentLink") + ", format: x-fmt}":                                   besideRefKept{},
		"{" + ref("TextLink") + ", format: x-fmt}":                                      besideRefKept{},
		"{" + ref("TypedLink") + ", format: uuid}":                                      besideRefNone{},
		"{" + ref("LoopA") + ", format: uuid}":                                          besideRefNone{},
		"{" + ref("S") + ", format: uuid, contentEncoding: b}":                          besideRefNone{},
		"{" + ref("E") + ", format: uuid}":                                              besideRefKept{},
		"{" + ref("E") + ", format: email}":                                             besideRefRestricts{},
		"{" + ref("SN") + ", format: x-fmt}":                                            besideRefRestricts{},
		"{" + ref("Conjoined") + ", format: x-fmt}":                                     besideRefRestricts{},
		"{allOf: [{" + ref("Conjoined") + "}, {format: uuid}]}":                         besideRefConjunctIsPrincipal{},
		"{" + ref("ConjoinedText") + ", contentEncoding: base64}":                       besideRefConjunctIsPrincipal{},
		"{" + ref("ConjoinedContent") + ", contentEncoding: base64}":                    besideRefRestricts{},
		"{" + ref("ConjoinedFormatMedia") + ", contentEncoding: base64}":                besideRefConjunctIsPrincipal{},
		"{" + ref("ConjoinedMediaFormat") + ", contentEncoding: base64}":                besideRefConjunctIsPrincipal{},
		"{" + ref("MixedLink") + ", format: x-fmt}":                                     besideRefNone{},
		"{allOf: [{" + ref("S") + "}, {format: uuid}, {contentMediaType: text/plain}]}": besideRefNone{},
		"{" + ref("NoKind") + ", format: x-fmt}":                                        besideRefNone{},
		"{" + ref("TwoKinds") + ", format: x-fmt}":                                      besideRefNone{},
		"{" + ref("ObjectKind") + ", format: x-fmt}":                                    besideRefNone{},
		"{" + ref("FalseConjunct") + ", format: x-fmt}":                                 besideRefNone{},
		"{" + ref("E") + ", contentEncoding: base64}":                                   besideRefNone{},
		"{" + ref("EnumLink") + ", format: email}":                                      besideRefRestates{},
		"{" + ref("EnumLink") + ", format: uuid}":                                       besideRefKept{},
		"{" + ref("EnumLink") + ", format: hostname}":                                   besideRefKept{},
		"{" + ref("EF") + ", format: uuid}":                                             besideRefNone{},
		"{" + ref("Obj") + ", format: uuid}":                                            besideRefNone{},
		"{" + ref("Const") + ", format: uuid}":                                          besideRefNone{},
	}
	var spec strings.Builder
	spec.WriteString(besideRefTargets)
	names := map[string]string{}
	i := 0
	for use := range uses {
		name := fmt.Sprintf("Use%d", i)
		names[name] = use
		fmt.Fprintf(&spec, "    %s: %s\n", name, use)
		i++
	}
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", spec.String()))
	for name, use := range names {
		schema := StatedIn(lowerer, componentSchema(t, lowerer, name))
		read := besideRefOf(lowerer.Ctx, schema)
		assert.Equal(t, uses[use], read.outcome, use)
		content := ""
		if read.outcome == (besideRefRestricts{}) && strings.Contains(use, "contentEncoding") {
			content = "base64"
		}
		assert.Equal(t, content, RestrictionContentEncoding(lowerer.Ctx, schema), "%s: what the restriction carries", use)
	}
}

// TestBesideRef_AChainIsReadToItsBound holds the walk of a target's chain to
// maxScalarChainNodes schemas: within it a format beside the chain is chosen
// over its root, past it the chain is cut and read as ending on no scalar. The
// chain is counted whole, so a position nearer its end, read first, moves
// nothing.
func TestBesideRef_AChainIsReadToItsBound(t *testing.T) {
	t.Parallel()
	chain := func(hops int) string {
		var builder strings.Builder
		builder.WriteString("    F: {allOf: [{$ref: '#/components/schemas/C0'}, {format: uuid}]}\n")
		builder.WriteString("    Mid: {allOf: [{$ref: '#/components/schemas/C1'}, {format: uuid}]}\n")
		for i := range hops - 1 {
			fmt.Fprintf(&builder, "    C%d: {allOf: [{$ref: '#/components/schemas/C%d'}]}\n", i, i+1)
		}
		fmt.Fprintf(&builder, "    C%d: {type: string}\n", hops-1)
		return builder.String()
	}
	for _, hops := range []int{maxScalarChainNodes, maxScalarChainNodes + 1} {
		var want besideRefOutcome = besideRefConjunctIsPrincipal{}
		cut := false
		if hops > maxScalarChainNodes {
			want, cut = besideRefNone{}, true
		}
		for _, order := range [][]string{{"F", "Mid"}, {"Mid", "F"}} {
			lowerer, _ := LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", chain(hops)))
			reads := map[string]keywordBesideRef{}
			for _, name := range order {
				reads[name] = besideRefOf(lowerer.Ctx, StatedIn(lowerer, componentSchema(t, lowerer, name)))
			}
			assert.Equal(t, want, reads["F"].outcome, "%d schemas, read in order %v", hops, order)
			assert.Equal(t, cut, reads["F"].cut, "%d schemas, read in order %v", hops, order)
			assert.Equal(t, besideRefConjunctIsPrincipal{}, reads["Mid"].outcome, "%d schemas, read in order %v: Mid lands on one fewer", hops, order)
			assert.False(t, reads["Mid"].cut, "%d schemas, read in order %v", hops, order)
		}
	}
}

// TestBesideRefDecision_DecidesNothingWithoutItsPrincipal holds the decision
// to the conjunct the reading chooses: read without it, it decides nothing, so
// the choice proper does.
func TestBesideRefDecision_DecidesNothingWithoutItsPrincipal(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", "    S: {type: string}\n"+
		"    F: {allOf: [{$ref: '#/components/schemas/S'}, {format: uuid}]}\n"))
	schema := StatedIn(lowerer, componentSchema(t, lowerer, "F"))
	comp := allOfEntries(lowerer.Ctx, schema, "")
	admissionReader := newAdmissionReader(lowerer.Ctx)
	conjuncts, _ := (conjunctChooser{reader: &admissionReader}).conjuncts(schema, comp.entries, false)
	require.Len(t, conjuncts, 3)
	_, decided := besideRefDecision(lowerer.Ctx, schema, len(comp.entries), conjuncts[:2])
	assert.False(t, decided, "the conjunct of the chosen format is no conjunct read")
	_, decided = besideRefDecision(lowerer.Ctx, schema, len(comp.entries), conjuncts)
	assert.True(t, decided)
}

// TestBesideRefDecision_AChosenContentEncodingReadsNoForm holds the twin
// reading of a contentEncoding chosen beside a $ref to a value read from the
// text to the string its flat twin admits: the content vocabulary names no
// format, so the conjunction's combined reading holds the target's form alone.
func TestBesideRefDecision_AChosenContentEncodingReadsNoForm(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", "    T: {type: string, format: date-time}\n"+
		"    F: {allOf: [{$ref: '#/components/schemas/T'}, {contentEncoding: base64}]}\n"))
	schema := StatedIn(lowerer, componentSchema(t, lowerer, "F"))
	comp := allOfEntries(lowerer.Ctx, schema, "")
	admissionReader := newAdmissionReader(lowerer.Ctx)
	conjuncts, _ := (conjunctChooser{reader: &admissionReader}).conjuncts(schema, comp.entries, false)
	decided, ok := besideRefDecision(lowerer.Ctx, schema, len(comp.entries), conjuncts)
	require.True(t, ok)
	refined, refines := decisionRefines(decided)
	require.True(t, refines)
	spelled := make([]string, 0, len(refined.admittedTogether.forms))
	for _, form := range refined.admittedTogether.forms {
		spelled = append(spelled, form.spelled)
	}
	assert.Equal(t, []string{"date-time"}, spelled)
	assert.Equal(t, refContentEncodesText, refined.refChoiceReasons[0], "the $ref passed over sat beside the encoding")
	assert.False(t, besideRefOf(lowerer.Ctx, schema).readsContentOf(besideRefOf(lowerer.Ctx, schema).conjunctSchema),
		"a contentEncoding chosen as the principal lowers the scalar itself rather than restricting the $ref")
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"maps"
	"slices"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/pass"
)

// refBoundTargets are the components the rows below reach by a $ref: a
// bounded string, an alias of it, a string with the bound beside its own $ref,
// an allOf writing the bound on an entry, a bounded integer, and an instant
// whose text a length bounds.
var refBoundTargets = []string{
	"RefBoundT: {type: string, maxLength: 3}",
	"RefBoundAlias: {$ref: '#/components/schemas/RefBoundT'}",
	"RefBoundU: {type: string}",
	"RefBoundChain: {$ref: '#/components/schemas/RefBoundU', maxLength: 3}",
	"RefBoundAllOf: {allOf: [{type: string}, {maxLength: 3}]}",
	"RefBoundN: {type: integer, maximum: 10}",
	"RefBoundInstant: {type: string, format: date-time, maxLength: 30}",
}

// refBoundTo is the $ref to the component of refBoundTargets named.
func refBoundTo(name string) string { return "$ref: '#/components/schemas/RefBound" + name + "'" }

// refBoundRow is the row name holding set, the keywords of a value set beside
// a string, to bound written flat in every placement, and to the $ref to each
// of targets written with set in every placement, each under its own prefix.
func refBoundRow(name, set, bound string, targets ...string) openapitest.Row {
	spellings := openapitest.Spellings("type: string, "+set, bound)
	for _, target := range targets {
		spellings = alsoSpelt(spellings, target, openapitest.Spellings(refBoundTo(target), set))
	}
	return openapitest.Row{Name: name, Spellings: spellings}
}

// refBoundRows are the rows TestEnumMemberBounds_ATargetsBoundsReachTheEnum
// holds alike: a bound a $ref's target writes, along every chain, reaches the
// value set beside the $ref as the same bound written flat does.
func refBoundRows() []openapitest.Row {
	stringTargets := []string{"T", "Alias", "Chain", "AllOf"}
	crossed := alsoSpelt(openapitest.Spellings("type: string, enum: [a, abcd]", "maxLength: 3", "minLength: 5"),
		"T", openapitest.Spellings(refBoundTo("T"), "minLength: 5", "enum: [a, abcd]"))
	numeric := alsoSpelt(openapitest.Spellings("type: integer, enum: [1, 20]", "maximum: 10"),
		"N", openapitest.Spellings(refBoundTo("N"), "enum: [1, 20]"))
	text := alsoSpelt(openapitest.Spellings("type: string, format: date-time, enum: ['2020-01-01T00:00:00Z']", "maxLength: 30"),
		"Instant", openapitest.Spellings(refBoundTo("Instant"), "enum: ['2020-01-01T00:00:00Z']"))
	return []openapitest.Row{
		refBoundRow("One", "enum: [a, abcd]", "maxLength: 3", stringTargets...),
		refBoundRow("All", "enum: [abcd, abcde]", "maxLength: 3", stringTargets...),
		refBoundRow("Meet", "oneOf: [{const: a}, {const: abcd}]", "maxLength: 3", stringTargets...),
		{Name: "Crossed", Spellings: crossed},
		{Name: "Numeric", Spellings: numeric},
		{Name: "Text", Spellings: text},
	}
}

// TestEnumMemberBounds_ATargetsBoundsReachTheEnum holds a value set beside a
// $ref, in every placement, at a component and a property, in either
// component order, to the set written flat beside the bounds the target
// writes, the target being the bounded schema, an alias of it, a $ref with
// the bound beside it or an allOf with the bound on an entry; the $ref, kept
// verbatim, is forgiven. Each spelling then draws its flat twin's findings,
// and its target none: pass/enum-member-outside-bounds where some members are
// refused, openapi/unsatisfiable-schema where all are or at a refused union
// member, and pass/bounds-admit-no-value alone for crossed bounds.
func TestEnumMemberBounds_ATargetsBoundsReachTheEnum(t *testing.T) {
	t.Parallel()
	rows := refBoundRows()
	readings := compileSpellingRowsWith(t, openapi.Options{}, "3.1.0", refBoundTargets, rows)
	forgiveKeptRef(t, readings, rows, "$ref: '#/components/schemas/RefBound")
	openapitest.RequireRowsAlike(t, readings, rows, "Flat")
	const at = "/components/schemas/"
	schemas := slices.Clone(refBoundTargets)
	var want []wantFinding
	for _, row := range rows {
		for _, spelling := range slices.Sorted(maps.Keys(row.Spellings)) {
			name := row.Name + "_" + spelling
			schemas = append(schemas, name+": "+row.Spellings[spelling])
			want = append(want, refBoundFindings(row.Name, at+name, row.Spellings[spelling])...)
		}
	}
	inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
		doc, diags := compileUnrefused(t, admissionSpec("3.1.0", "", schemas...))
		found, err := pass.Validate(t.Context(), doc)
		require.NoError(t, err)
		requireErrorsAndWarnings(t, slices.Concat(diags, found), want)
	})
}

// refBoundFindings is what the spelling written as text of the row named, at
// pointer, draws: each finding of its flat twin, at the position, but a
// refused member of a union of value sets, which is reported where it is
// written.
func refBoundFindings(row, pointer, text string) []wantFinding {
	switch row {
	case "One":
		return []wantFinding{{code: "pass/enum-member-outside-bounds", pointer: pointer, contains: []string{`"abcd" by its maxLength`}}}
	case "Numeric":
		return []wantFinding{{code: "pass/enum-member-outside-bounds", pointer: pointer, contains: []string{"20 by its max"}}}
	case "All":
		return []wantFinding{{code: "openapi/unsatisfiable-schema", pointer: pointer, contains: []string{"each member lying outside the bounds"}}}
	case "Crossed":
		return []wantFinding{{code: "pass/bounds-admit-no-value", pointer: pointer, contains: []string{"none has at least 5 characters and at most 3"}}}
	case "Meet":
		return []wantFinding{{code: "openapi/unsatisfiable-schema", pointer: pointer + refusedMemberAt(text), contains: []string{`member "abcd"`}}}
	default:
		return nil
	}
}

// refusedMemberAt is where text, a schema's spelling, writes `const: abcd`, as
// a pointer from the schema, empty where it writes none.
func refusedMemberAt(text string) string {
	var root yaml.Node
	if yaml.Unmarshal([]byte(text), &root) != nil || len(root.Content) == 0 {
		return ""
	}
	type place struct {
		node    *yaml.Node
		pointer string
	}
	pending := []place{{node: root.Content[0]}}
	for len(pending) > 0 {
		next := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		for i, child := range next.node.Content {
			switch {
			case next.node.Kind == yaml.SequenceNode:
				pending = append(pending, place{child, next.pointer + "/" + strconv.Itoa(i)})
			case i%2 == 1 && next.node.Content[i-1].Value == "const" && child.Value == "abcd":
				return next.pointer + "/const"
			case i%2 == 1:
				pending = append(pending, place{child, next.pointer + "/" + next.node.Content[i-1].Value})
			}
		}
	}
	return ""
}

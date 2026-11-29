// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/dexpace/morphic/ir"
)

// pairBranches are the branches the union pairs below are written from.
var pairBranches = map[string]string{
	"objp": "{type: object, properties: {x: {type: string}}}", "objq": "{type: object, properties: {y: {type: string}}}",
	"obj": "{type: object}", "str": "{type: string}", "arr": "{type: array}", "nul": "{type: 'null'}",
	"req": "{required: [a]}", "any": "{}", "ea": "{type: string, enum: [a]}", "eb": "{type: string, enum: [b]}",
	"strnul": "{type: [string, 'null']}", "rstr": "{$ref: '#/components/schemas/Kstr'}",
	"rnul": "{$ref: '#/components/schemas/Knul'}", "enul": "{enum: [null]}", "cnul": "{const: null}",
	"uni": "{oneOf: [{type: string}, {type: integer}]}", "runi": "{$ref: '#/components/schemas/Kuni'}",
}

// unionPairs are a oneOf and an anyOf each, by the branches they write: both
// declaring shape, one of them, neither; null alone; sharing null alone, no
// kind, or no value of one kind; a null branch passed over or written beside
// another kind, or through a $ref beside an inline one; an object both share,
// which a scalar body does not; null as a value set; a branch that is a union,
// inline or named; and three branches, one dead. A discriminator on either
// union refuses the pair reading, so the two compose (#2104): none is here.
var unionPairs = []struct{ name, oneOf, anyOf string }{
	{"both declare shape", "objp objq", "obj"},
	{"the anyOf declares shape", "str", "objp str"},
	{"neither declares shape", "req", "any"},
	{"null alone", "nul", "nul"},
	{"null and a ref", "req", "nul rstr"},
	{"refs on both", "objp rstr", "rstr"},
	{"sharing null alone", "objp nul", "str nul"},
	{"sharing no kind", "str", "arr"},
	{"sharing no value of a kind", "ea", "eb"},
	{"a null branch passed over", "obj", "objp rnul"},
	{"shapeless sharing no value", "nul", "str"},
	{"a branch admitting null", "strnul objp", "any"},
	{"null through a ref and inline", "objp rnul", "obj nul"},
	{"sharing a kind the body does not", "objp str", "obj nul"},
	{"a value set of null", "enul", "str"},
	{"a const of null", "cnul", "arr"},
	{"a branch that is a union", "uni", "str nul"},
	{"a branch naming a union", "runi", "str"},
	{"three branches, one dead beside an object", "objp objq str", "obj"},
}

// pairBodies are the bodies the pairs are written beside, none among them.
var pairBodies = []struct{ name, body string }{
	{"none", ""},
	{"object", "type: object, properties: {a: {type: string}}"},
	{"ref to an object", "$ref: '#/components/schemas/T'"},
	{"object or null", "type: [object, 'null'], properties: {a: {type: string}}"},
	{"string or null", "type: [string, 'null']"},
	{"array", "type: array, items: {type: string}"},
	{"string", "type: string"},
	{"ref to an object or null", "$ref: '#/components/schemas/TN'"},
}

// pairUnion writes the branch list names name, in reverse where reversed.
func pairUnion(names string, reversed bool) string {
	branches := strings.Fields(names)
	if reversed {
		slices.Reverse(branches)
	}
	for i, b := range branches {
		branches[i] = pairBranches[b]
	}
	return "[" + strings.Join(branches, ", ") + "]"
}

// pairSpellings writes a oneOf and an anyOf beside body in the flat spelling,
// beside an allOf of the body, on one entry and on two in either order, and
// each one allOf deeper; reversed reverses the entries and the keywords.
func pairSpellings(body, oneOf, anyOf string, reversed bool) map[string]string {
	unions := []string{"oneOf: " + oneOf, "anyOf: " + anyOf}
	if reversed {
		slices.Reverse(unions)
	}
	both := strings.Join(unions, ", ")
	order := func(entries ...string) string {
		if reversed {
			slices.Reverse(entries)
		}
		return "{allOf: [" + strings.Join(entries, ", ") + "]}"
	}
	withBody := func(entries ...string) string {
		if body == "" {
			return order(entries...)
		}
		return order(append([]string{"{" + body + "}"}, entries...)...)
	}
	spellings := map[string]string{
		"one":    withBody("{" + both + "}"),
		"nest":   withBody("{allOf: [{" + both + "}]}"),
		"two":    withBody("{oneOf: "+oneOf+"}", "{anyOf: "+anyOf+"}"),
		"tworev": withBody("{anyOf: "+anyOf+"}", "{oneOf: "+oneOf+"}"),
		"deep":   withBody(order("{oneOf: "+oneOf+"}", "{anyOf: "+anyOf+"}")),
	}
	if body == "" {
		spellings["flat"] = "{" + both + "}"
		return spellings
	}
	spellings["flat"] = "{" + body + ", " + both + "}"
	spellings["beside"] = "{allOf: [{" + body + "}], " + both + "}"
	return spellings
}

// pairView is what a spelling's position is held to: its node's kind, each
// variant as what it is, the keys it keeps with their reasons, and the codes
// and severities of the findings at it, infos counted once.
type pairView struct {
	Kind     ir.TypeKind
	Variants []variantView
	Kept     map[string]ir.UnmodeledReason
	Findings []string
}

// variantView is what a variant is: whether its reference admits null, its
// target's kind, the properties and required ones a model holds with those
// of what it composes, a scalar's base and an enum's members.
type variantView struct {
	Nullable   bool
	Kind       ir.TypeKind
	Properties []string
	Required   []string
	Base       string
	Members    []string
}

// viewOfVariant reads what the variant ref names in doc is.
func viewOfVariant(doc *ir.Document, ref ir.TypeRef) variantView {
	variantViewValue := variantView{Nullable: ref.Nullable}
	td := doc.Types[ref.Target]
	if td == nil {
		variantViewValue.Base = string(ref.Target)
		return variantViewValue
	}
	variantViewValue.Kind = td.Kind()
	switch n := td.(type) {
	case *ir.Model:
		models := []*ir.Model{n}
		for _, typeRef := range slices.Concat(n.Mixins, baseOf(n.Base)) {
			if model, ok := doc.Types[typeRef.Target].(*ir.Model); ok {
				models = append(models, model)
			}
		}
		for _, model := range models {
			for _, property := range model.Properties {
				variantViewValue.Properties = append(variantViewValue.Properties, property.Name.Source)
				if property.Required {
					variantViewValue.Required = append(variantViewValue.Required, property.Name.Source)
				}
			}
		}
		slices.Sort(variantViewValue.Properties)
		slices.Sort(variantViewValue.Required)
	case *ir.Scalar:
		variantViewValue.Base = strings.TrimPrefix(string(n.Base.Target), "type/primitive/")
	case *ir.Enum:
		for _, enumMember := range n.Members {
			variantViewValue.Members = append(variantViewValue.Members, fmt.Sprint(enumMember.Value))
		}
	}
	return variantViewValue
}

// baseOf is base as a list, empty where there is none.
func baseOf(base *ir.TypeRef) []ir.TypeRef {
	if base == nil {
		return nil
	}
	return []ir.TypeRef{*base}
}

// viewOfPair reads the view of the component name in doc.
func viewOfPair(doc *ir.Document, diags []ir.Diagnostic, name string) pairView {
	pointer := "/components/schemas/" + name
	td := doc.Types[ir.TypeID("type/openapi"+pointer)]
	if td == nil {
		return pairView{}
	}
	pairViewValue := pairView{Kind: td.Kind(), Kept: map[string]ir.UnmodeledReason{}}
	if union, ok := td.(*ir.Union); ok {
		for _, variant := range union.Variants {
			pairViewValue.Variants = append(pairViewValue.Variants, viewOfVariant(doc, variant.Type))
		}
	}
	for key, entry := range td.Common().Unmodeled {
		pairViewValue.Kept[entryNodes.ReplaceAllString(key, "")] = entry.Reason
	}
	infos := map[string]bool{}
	for _, diagnostic := range diags {
		at := string(diagnostic.Provenance.Pointer)
		if at != pointer && !strings.HasPrefix(at, pointer+"/") {
			continue
		}
		finding := string(diagnostic.Severity) + " " + diagnostic.Code
		if diagnostic.Severity == ir.SeverityInfo {
			infos[finding] = true
			continue
		}
		pairViewValue.Findings = append(pairViewValue.Findings, finding)
	}
	slices.Sort(pairViewValue.Findings)
	pairViewValue.Findings = slices.Concat(slices.Sorted(maps.Keys(infos)), pairViewValue.Findings)
	return pairViewValue
}

// isInfo reports whether finding, a severity and a code, is an info.
func isInfo(finding string) bool { return strings.HasPrefix(finding, string(ir.SeverityInfo)+" ") }

// pairIssues matches the reason of an open group: the open issue holding the
// mechanism, then why.
var pairIssues = regexp.MustCompile(`^#2109: `)

// pairOpen are the groups, by body and pair, whose spellings split by a
// mechanism an open issue holds for one union too: a pair's null beside a
// $ref, which the nullable-inference policy widens beside the $ref alone
// (#2109). Each cites its issue and must still split. A union beside a scalar
// body, a type list holding an object and null, and a list on an entry lower
// alike in every spelling, so none of them is open (GitHub #2108, #2111,
// #2112).
var pairOpen = map[[2]string]string{
	{"ref to an object", "null through a ref and inline"}: "#2109: the flat spelling's $ref is widened to admit null, the others' not",
}

// TestElection_AUnionPairLowersAlikeInEverySpelling holds that a oneOf and an
// anyOf, of each pair above, beside each body above or none, lower alike in
// the flat spelling and the six allOf spellings, in either order of the
// entries, the branches, the keywords and the components: the same kind of
// node, the same variants, each as what it is, the same keys kept with the
// same reasons and the same findings, wherever each stands (GitHub #2011,
// #2108, #2111, #2112). A spelling writing one union flat and the other on an
// entry is held in union_beside_body_test.go.
func TestElection_AUnionPairLowersAlikeInEverySpelling(t *testing.T) {
	t.Parallel()
	for group, why := range pairOpen {
		if !pairIssues.MatchString(why) {
			t.Errorf("%v is open for no question an open issue holds: %s", group, why)
		}
	}
	for _, body := range pairBodies {
		t.Run(body.name, func(t *testing.T) {
			t.Parallel()
			for _, reversed := range []bool{false, true} {
				pairGroupsAlike(t, body.name, body.body, reversed)
			}
		})
	}
}

// pairGroupsAlike compiles every pair beside body in every spelling and holds
// each spelling to the flat one.
func pairGroupsAlike(t *testing.T, name, body string, reversed bool) {
	t.Helper()
	schemas := []string{"TN: {type: [object, 'null'], properties: {a: {type: string}}}",
		"Kstr: {type: string}", "Knul: {type: 'null'}", "Kuni: {oneOf: [{type: string}, {type: integer}]}"}
	for i, pair := range unionPairs {
		oneOf, anyOf := pairUnion(pair.oneOf, reversed), pairUnion(pair.anyOf, reversed)
		spellings := pairSpellings(body, oneOf, anyOf, reversed)
		for _, spelling := range slices.Sorted(maps.Keys(spellings)) {
			schemas = append(schemas, fmt.Sprintf("P%d%s: %s", i, spelling, spellings[spelling]))
		}
	}
	doc, diags := compileAnnotationSpec(t, "pairs", bothKeywordsDoc("3.1.0", "", reversed, schemas...))
	for i, pair := range unionPairs {
		apart := map[string]string{}
		for _, spelling := range slices.Sorted(maps.Keys(pairSpellings(body, "[]", "[]", false))) {
			flat := viewOfPair(doc, diags, fmt.Sprintf("P%dflat", i))
			if diff := cmp.Diff(flat, viewOfPair(doc, diags, fmt.Sprintf("P%d%s", i, spelling))); diff != "" {
				apart[spelling] = diff
			}
		}
		why, open := pairOpen[[2]string{name, pair.name}]
		switch {
		case open && len(apart) == 0:
			t.Errorf("%s, reversed %t: open (%s) but lowers alike: stale", pair.name, reversed, why)
		case !open && len(apart) > 0:
			t.Errorf("%s, reversed %t: spellings differ from the flat (-flat +spelling): %v", pair.name, reversed, apart)
		}
	}
}

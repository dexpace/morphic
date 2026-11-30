// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/ir"
)

// bodyView is what a reader of a position is given, with every pointer the
// spelling oracle relocates left out: what its reference names (a primitive, a
// named component, or a node the position owns, by namespace and facts),
// whether it admits null, the node's facts down to a bounded depth, and at a
// property what the property keeps.
type bodyView struct {
	Ref           string
	Space         string
	Nullable      bool
	Kind          ir.TypeKind
	Base          *bodyView
	Mixins        []bodyView
	Properties    []string
	PropertyTypes []bodyView
	Requires      []string
	Additional    ir.AdditionalMode
	CatchAll      *bodyView
	Encoding      string
	Constraints   string
	ValueType     ir.PrimitiveKind
	Members       []string
	Variants      []bodyView
	Exclusive     bool
	Closed        bool
	Discriminator string
	Kept          map[string]ir.UnmodeledReason
	PropertyKept  map[string]ir.UnmodeledReason
}

// bodyViewDepth bounds how deep a view reads nested nodes: a variant's base's
// property is as deep as any row below asks.
const bodyViewDepth = 4

// keptEntryIndex names no allOf entry in a kept key: the index an entry is
// kept under, written plain or after the minted marker.
var keptEntryIndex = regexp.MustCompile(`/?allOf/(-/)?\d+`)

// relocatedKey is key, an Unmodeled key, with each allOf entry it names left
// out, as the spelling oracle relocates it.
func relocatedKey(key string) string {
	return strings.Replace(keptEntryIndex.ReplaceAllString(key, ""), "openapi:/", "openapi:", 1)
}

// viewOfRef describes what ref names in doc, components and primitives by name.
func viewOfRef(doc *ir.Document, ref ir.TypeRef, depth int) bodyView {
	target := string(ref.Target)
	view := bodyView{Nullable: ref.Nullable}
	if primitive, ok := strings.CutPrefix(target, "type/primitive/"); ok {
		view.Ref = primitive
		return view
	}
	if name, ok := strings.CutPrefix(target, "type/openapi/components/schemas/"); ok && !strings.Contains(name, "/") {
		view.Ref = "component " + name
		return view
	}
	space, _, _ := strings.Cut(strings.TrimPrefix(target, "type/"), "/")
	view.Space = space
	node := doc.Types[ref.Target]
	if node == nil || depth >= bodyViewDepth {
		return view
	}
	describeNode(doc, node, depth, &view)
	return view
}

// viewOfComponent describes the component name's own node in doc, its
// reference read from holder's property of that name, which admits null where
// a reader of the component is given null.
func viewOfComponent(doc *ir.Document, name, holder string) bodyView {
	view := bodyView{Space: "openapi"}
	if model, ok := doc.Types[componentID(holder)].(*ir.Model); ok {
		if property, found := propertyByWire(model, name); found {
			view.Nullable = property.Type.Nullable
		}
	}
	if node := doc.Types[componentID(name)]; node != nil {
		describeNode(doc, node, 0, &view)
	}
	return view
}

// viewOfProperty describes the type of holder's property wire in doc, and
// what the property itself keeps.
func viewOfProperty(doc *ir.Document, holder, wire string) bodyView {
	model, ok := doc.Types[componentID(holder)].(*ir.Model)
	if !ok {
		return bodyView{Ref: "no holder"}
	}
	property, found := propertyByWire(model, wire)
	if !found {
		return bodyView{Ref: "no property"}
	}
	view := viewOfRef(doc, property.Type, 0)
	view.PropertyKept = map[string]ir.UnmodeledReason{}
	for key, entry := range property.Unmodeled {
		view.PropertyKept[relocatedKey(key)] = entry.Reason
	}
	return view
}

// describeNode fills view with node's facts.
func describeNode(doc *ir.Document, node ir.TypeDef, depth int, view *bodyView) {
	view.Kind = node.Kind()
	view.Kept = map[string]ir.UnmodeledReason{}
	for key, entry := range node.Common().Unmodeled {
		view.Kept[relocatedKey(key)] = entry.Reason
	}
	nested := func(ref ir.TypeRef) bodyView { return viewOfRef(doc, ref, depth+1) }
	switch typed := node.(type) {
	case *ir.Scalar:
		view.Base = refView(typed.Base, nested)
		view.Constraints = constraintsText(typed.Constraints)
		view.Encoding = encodingName(typed.Encoding)
	case *ir.List:
		element := nested(typed.ElementType)
		view.Base = &element
		view.Constraints = constraintsText(typed.Constraints)
	case *ir.Enum:
		for _, member := range typed.Members {
			view.Members = append(view.Members, fmt.Sprint(member.Value))
		}
		view.ValueType = typed.ValueType
		view.Closed = typed.Closed
		view.Constraints = constraintsText(typed.Constraints)
	case *ir.Union:
		for _, variant := range typed.Variants {
			view.Variants = append(view.Variants, nested(variant.Type))
		}
		view.Exclusive = typed.Exclusive
		view.Constraints = constraintsText(typed.Constraints)
		if typed.Discriminator != nil {
			view.Discriminator = typed.Discriminator.PropertyName
		}
	case *ir.Model:
		describeModel(typed, nested, view)
	case *ir.Literal:
		view.Members = []string{fmt.Sprint(typed.Value)}
		view.ValueType = typed.ValueType
	}
}

// describeModel fills view with model's facts.
func describeModel(model *ir.Model, nested func(ir.TypeRef) bodyView, view *bodyView) {
	view.Base = refView(model.Base, nested)
	for _, mixin := range model.Mixins {
		view.Mixins = append(view.Mixins, nested(mixin))
	}
	for _, property := range model.Properties {
		name := property.Name.Source
		if property.Required {
			name += " required"
		}
		view.Properties = append(view.Properties, name)
		view.PropertyTypes = append(view.PropertyTypes, nested(property.Type))
	}
	view.Requires = slices.Clone(model.Requires)
	view.Additional = model.Additional
	if model.AdditionalProperties != nil {
		view.CatchAll = refView(model.AdditionalProperties.Value, nested)
	}
	view.Constraints = constraintsText(model.Constraints)
	if model.Discriminator != nil {
		view.Discriminator = model.Discriminator.PropertyName
	}
}

// refView is the view of ref, nil where there is none.
func refView(ref *ir.TypeRef, nested func(ir.TypeRef) bodyView) *bodyView {
	if ref == nil {
		return nil
	}
	view := nested(*ref)
	return &view
}

// constraintsText is constraints as its JSON, empty where there are none.
func constraintsText(constraints *ir.Constraints) string {
	if constraints == nil {
		return ""
	}
	text, err := json.Marshal(constraints, json.Deterministic(true))
	if err != nil {
		return "unencodable: " + err.Error()
	}
	return string(text)
}

// encodingName is encoding's name, empty where there is none.
func encodingName(encoding *ir.Encoding) string {
	if encoding == nil {
		return ""
	}
	return encoding.Name
}

// findingsBeneath lists the severity and code of each finding at pointer or beneath
// it, an info once however often it is drawn, warnings and errors each time.
func findingsBeneath(diags []ir.Diagnostic, pointer string) []string {
	infos := map[string]bool{}
	var others []string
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
		others = append(others, finding)
	}
	slices.Sort(others)
	return slices.Concat(slices.Sorted(maps.Keys(infos)), others)
}

// countBeneath is how many findings of code and severity lie at pointer or beneath it.
func countBeneath(diags []ir.Diagnostic, code string, severity ir.Severity, pointer string) int {
	count := 0
	for _, diagnostic := range diags {
		at := string(diagnostic.Provenance.Pointer)
		if diagnostic.Code == code && diagnostic.Severity == severity && (at == pointer || strings.HasPrefix(at, pointer+"/")) {
			count++
		}
	}
	return count
}

// messagesBeneath lists the messages of the findings of code at pointer or beneath it.
func messagesBeneath(diags []ir.Diagnostic, code, pointer string) []string {
	var out []string
	for _, diagnostic := range diags {
		at := string(diagnostic.Provenance.Pointer)
		if diagnostic.Code == code && (at == pointer || strings.HasPrefix(at, pointer+"/")) {
			out = append(out, diagnostic.Message)
		}
	}
	return out
}

// spelledPosition is one spelling of a schema at one position: the view of
// what it lowers to and the findings at it.
type spelledPosition struct {
	View     bodyView
	Findings []string
}

// bodyHolder is the component whose properties hold a reference to each
// component a spelling row declares, so the reference's null is read.
const bodyHolder = "Holder"

// spellingRow is a schema written in several spellings, each a component.
type spellingRow struct {
	name      string
	spellings map[string]string
}

// compileSpellingRows is compileSpellingRowsWith at 3.1 and the default
// options.
func compileSpellingRows(
	t *testing.T, shared []string, rows []spellingRow,
) map[bool]map[string]map[string]map[string]spelledPosition {
	t.Helper()
	return compileSpellingRowsWith(t, openapi.Options{}, "3.1.0", shared, rows)
}

// compileSpellingRowsWith compiles every spelling of every row at version
// beside shared, under options, as components and as properties of a holder
// of its own, and returns each spelling's component and property readings, by
// row, spelling and position, in both orders of the components.
func compileSpellingRowsWith(
	t *testing.T, options openapi.Options, version string, shared []string, rows []spellingRow,
) map[bool]map[string]map[string]map[string]spelledPosition {
	t.Helper()
	var schemas, references, properties []string
	for _, row := range rows {
		for _, spelling := range slices.Sorted(maps.Keys(row.spellings)) {
			name := row.name + "_" + spelling
			schemas = append(schemas, name+": "+row.spellings[spelling])
			references = append(references, name+": {$ref: '#/components/schemas/"+name+"'}")
			properties = append(properties, name+": "+row.spellings[spelling])
		}
	}
	schemas = append(schemas, shared...)
	schemas = append(schemas,
		bodyHolder+": {type: object, properties: {"+strings.Join(references, ", ")+"}}",
		"Props: {type: object, properties: {"+strings.Join(properties, ", ")+"}}")
	out := map[bool]map[string]map[string]map[string]spelledPosition{}
	for _, reversed := range []bool{false, true} {
		ordered := slices.Clone(schemas)
		if reversed {
			slices.Reverse(ordered)
		}
		doc, diags, err := openapi.New().Compile(t.Context(), []compilers.Source{
			{Path: "spellings.yaml", Data: []byte(admissionSpec(version, "", ordered...))},
		}, compilers.Options{FormatOptions: options})
		require.NoError(t, err)
		requireVerifies(t, doc, diags)
		out[reversed] = readSpellingRows(doc, diags, rows)
	}
	return out
}

// readSpellingRows reads each spelling of rows in doc at its component and
// at its property of Props.
func readSpellingRows(
	doc *ir.Document, diags []ir.Diagnostic, rows []spellingRow,
) map[string]map[string]map[string]spelledPosition {
	out := map[string]map[string]map[string]spelledPosition{}
	for _, row := range rows {
		out[row.name] = map[string]map[string]spelledPosition{}
		for spelling := range row.spellings {
			name := row.name + "_" + spelling
			out[row.name][spelling] = map[string]spelledPosition{
				"component": {
					View:     viewOfComponent(doc, name, bodyHolder),
					Findings: findingsBeneath(diags, "/components/schemas/"+name),
				},
				"property": {
					View:     viewOfProperty(doc, "Props", name),
					Findings: findingsBeneath(diags, "/components/schemas/Props/properties/"+name),
				},
			}
		}
	}
	return out
}

// requireSpellingsAlike holds every spelling of each row to the one named
// first, at each position and in both component orders, and to the first
// order: the same view and the same findings.
func requireSpellingsAlike(
	t *testing.T, readings map[bool]map[string]map[string]map[string]spelledPosition, rows []spellingRow, first string,
) {
	t.Helper()
	for _, row := range rows {
		require.Contains(t, row.spellings, first, row.name)
		for _, reversed := range []bool{false, true} {
			for _, position := range []string{"component", "property"} {
				want := readings[false][row.name][first][position]
				for _, spelling := range slices.Sorted(maps.Keys(row.spellings)) {
					got := readings[reversed][row.name][spelling][position]
					if diff := cmp.Diff(want, got); diff != "" {
						t.Errorf("%s %s at the %s, components reversed %t, differs from %s (-%s +%s):\n%s",
							row.name, spelling, position, reversed, first, first, spelling, diff)
					}
				}
			}
		}
	}
}

// besideSpellings writes the union keywords union beside body in the
// spellings a union beside a body has: flat, beside an allOf of the body, on
// an entry after and before the body, one allOf deeper, and, for two
// keywords, split across entries and each beside an allOf holding the other.
// With no body there is no allOf of it to stand beside.
func besideSpellings(body, union string) map[string]string {
	entry := func(keywords string) string { return "{" + keywords + "}" }
	entries := func(written ...string) string {
		if body != "" {
			written = append([]string{entry(body)}, written...)
		}
		return "{allOf: [" + strings.Join(written, ", ") + "]}"
	}
	spellings := map[string]string{
		"Flat":  entry(union),
		"Entry": entries(entry(union)),
		"Deep":  entries("{allOf: [" + entry(union) + "]}"),
	}
	if body != "" {
		spellings["Flat"] = "{" + body + ", " + union + "}"
		spellings["Beside"] = "{allOf: [" + entry(body) + "], " + union + "}"
		spellings["EntryRev"] = "{allOf: [" + entry(union) + ", " + entry(body) + "]}"
	}
	first, second, two := splitUnionKeywords(union)
	if !two {
		return spellings
	}
	spellings["Split"] = entries(entry(first), entry(second))
	spellings["Mixed"] = strings.TrimSuffix(entries(entry(second)), "}") + ", " + first + "}"
	spellings["MixedRev"] = strings.TrimSuffix(entries(entry(first)), "}") + ", " + second + "}"
	return spellings
}

// splitUnionKeywords splits union, the text of one or two union keywords
// written "oneOf: [...], anyOf: [...]", at the second keyword.
func splitUnionKeywords(union string) (string, string, bool) {
	at := strings.Index(union, "], anyOf: ")
	if !strings.HasPrefix(union, "oneOf: ") || at < 0 {
		return union, "", false
	}
	return union[:at+1], union[at+3:], true
}

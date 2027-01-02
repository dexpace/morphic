// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// restView is what a reader of a position is given, with every pointer the
// spelling oracle relocates left out: what its reference names (a primitive, a
// named component, or a node the position owns, by namespace and facts),
// whether it admits null, the node's facts down to a bounded depth, and at a
// property what the property keeps.
type restView struct {
	Ref           string
	Space         string
	Nullable      bool
	Kind          ir.TypeKind
	Base          *restView
	Mixins        []restView
	Properties    []string
	PropertyTypes []restView
	Requires      []string
	Additional    ir.AdditionalMode
	CatchAll      *restView
	Encoding      string
	Constraints   string
	ValueType     ir.PrimitiveKind
	Members       []string
	Variants      []restView
	Exclusive     bool
	Closed        bool
	Discriminator string
	Kept          map[string]ir.UnmodeledReason
	PropertyKept  map[string]ir.UnmodeledReason
}

// maxReportedDifferences is how many differing spellings of one comparison
// print their difference, each cut after maxDifferenceLines lines: the rest are
// counted, as a bounded report is read.
const (
	maxReportedDifferences = 1
	maxDifferenceLines     = 40
	// maxNamedDifferences is how many differing spellings a report names.
	maxNamedDifferences = 12
)

// bodyViewDepth bounds how deep a view reads nested nodes: a variant's base's
// property is as deep as any row below asks.
const bodyViewDepth = 4

// relocatedKey is key, an Unmodeled key, with each allOf entry it names left
// out, as the spelling oracle relocates it.
func relocatedKey(key string) string {
	return strings.Replace(entryNodes.ReplaceAllString(key, ""), "openapi:/", "openapi:", 1)
}

// viewOfRef describes what ref names in doc, components and primitives by name.
func viewOfRef(doc *ir.Document, ref ir.TypeRef, depth int) restView {
	target := string(ref.Target)
	view := restView{Nullable: ref.Nullable}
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
func viewOfComponent(doc *ir.Document, name, holder string) restView {
	view := restView{Space: "openapi"}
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
func viewOfProperty(doc *ir.Document, holder, wire string) restView {
	model, ok := doc.Types[componentID(holder)].(*ir.Model)
	if !ok {
		return restView{Ref: "no holder"}
	}
	property, found := propertyByWire(model, wire)
	if !found {
		return restView{Ref: "no property"}
	}
	view := viewOfRef(doc, property.Type, 0)
	view.PropertyKept = map[string]ir.UnmodeledReason{}
	for key, entry := range property.Unmodeled {
		view.PropertyKept[relocatedKey(key)] = entry.Reason
	}
	return view
}

// describeNode fills view with node's facts.
func describeNode(doc *ir.Document, node ir.TypeDef, depth int, view *restView) {
	view.Kind = node.Kind()
	view.Kept = map[string]ir.UnmodeledReason{}
	for key, entry := range node.Common().Unmodeled {
		view.Kept[relocatedKey(key)] = entry.Reason
	}
	nested := func(ref ir.TypeRef) restView { return viewOfRef(doc, ref, depth+1) }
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
	case *ir.Primitive, *ir.Map, *ir.Tuple, *ir.External, *ir.Any:
	default:
	}
}

// describeModel fills view with model's facts.
func describeModel(model *ir.Model, nested func(ir.TypeRef) restView, view *restView) {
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
	view.Requires = slices.Clone(model.RequiredProperties)
	view.Additional = model.AdditionalPropertiesMode
	if model.AdditionalProperties != nil {
		view.CatchAll = refView(model.AdditionalProperties.Value, nested)
	}
	view.Constraints = constraintsText(model.Constraints)
	if model.Discriminator != nil {
		view.Discriminator = model.Discriminator.PropertyName
	}
}

// refView is the view of ref, nil where there is none.
func refView(ref *ir.TypeRef, nested func(ir.TypeRef) restView) *restView {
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
	for _, diagnostic := range diagsBeneath(diags, pointer) {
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
	for _, diagnostic := range byCode(diagsBeneath(diags, pointer), code) {
		if diagnostic.Severity == severity {
			count++
		}
	}
	return count
}

// messagesBeneath lists the messages of the findings of code at pointer or beneath it.
func messagesBeneath(diags []ir.Diagnostic, code, pointer string) []string {
	found := byCode(diagsBeneath(diags, pointer), code)
	out := make([]string, 0, len(found))
	for _, diagnostic := range found {
		out = append(out, diagnostic.Message)
	}
	return out
}

// spelledPosition is one spelling of a schema at one position: the view of
// what it lowers to and the findings at it.
type spelledPosition struct {
	View     restView
	Findings []string
}

// restHolder is the component whose properties hold a reference to each
// component a spelling row declares, so the reference's null is read.
const restHolder = "Holder"

// compileSpellingRows is compileSpellingRowsWith at 3.1 and the default
// options.
func compileSpellingRows(
	t *testing.T, shared []string, rows []openapitest.Row,
) openapitest.Readings[spelledPosition] {
	t.Helper()
	return compileSpellingRowsWith(t, openapi.Options{}, "3.1.0", shared, rows)
}

// compileSpellingRowsWith compiles every spelling of every row at version
// beside shared, under options, as components and as properties of a holder
// of its own, and returns each spelling's component and property readings, by
// row, spelling and position, in both orders of the components.
func compileSpellingRowsWith(
	t *testing.T, options openapi.Options, version string, shared []string, rows []openapitest.Row,
) openapitest.Readings[spelledPosition] {
	t.Helper()
	var schemas, references, properties []string
	for _, row := range rows {
		for _, spelling := range slices.Sorted(maps.Keys(row.Spellings)) {
			name := row.Name + "_" + spelling
			schemas = append(schemas, name+": "+row.Spellings[spelling])
			references = append(references, name+": {$ref: '#/components/schemas/"+name+"'}")
			properties = append(properties, name+": "+row.Spellings[spelling])
		}
	}
	schemas = append(schemas, shared...)
	schemas = append(schemas,
		restHolder+": {type: object, properties: {"+strings.Join(references, ", ")+"}}",
		"Props: {type: object, properties: {"+strings.Join(properties, ", ")+"}}")
	out := openapitest.Readings[spelledPosition]{}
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
	doc *ir.Document, diags []ir.Diagnostic, rows []openapitest.Row,
) map[string]map[string]map[string]spelledPosition {
	out := map[string]map[string]map[string]spelledPosition{}
	for _, row := range rows {
		out[row.Name] = map[string]map[string]spelledPosition{}
		for spelling := range row.Spellings {
			name := row.Name + "_" + spelling
			out[row.Name][spelling] = map[string]spelledPosition{
				"component": {
					View:     viewOfComponent(doc, name, restHolder),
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

// only is the spellings named of spellings.
func only(spellings map[string]string, names ...string) map[string]string {
	out := map[string]string{}
	for _, name := range names {
		out[name] = spellings[name]
	}
	return out
}

// alsoSpelt is spellings and, under prefix, each of more: one row written
// with a body that is itself what the row is held to, as a $ref to a schema
// stating nothing is.
func alsoSpelt(spellings map[string]string, prefix string, more map[string]string) map[string]string {
	out := maps.Clone(spellings)
	for name, text := range more {
		out[prefix+name] = text
	}
	return out
}

// forgiveness is what one kind of spelling alone draws, taken out of its
// reading so the spelling can be held to its row's first. The reading is
// required to hold it: a rule that finds nothing to take has stopped reaching.
type forgiveness struct {
	// applies reports whether the spelling written as text is one the rule reads.
	applies func(text string) bool
	// take returns reading without what applies' spellings alone draw, and
	// whether it held it; first is the row's first spelling's reading there.
	take func(reading, first spelledPosition) (spelledPosition, bool)
}

// forgive applies rule to every spelling of rows it reads, in every position
// and order of the components, and fails t where one holds nothing to take.
// first names the spelling a row is held to, whose reading take is given.
func forgive(t *testing.T, readings openapitest.Readings[spelledPosition], rows []openapitest.Row, first string, rule forgiveness) {
	t.Helper()
	for _, row := range rows {
		for spelling, text := range row.Spellings {
			if !rule.applies(text) {
				continue
			}
			for reversed := range readings {
				for position, reading := range readings[reversed][row.Name][spelling] {
					firstReading := readings[reversed][row.Name][first][position]
					taken, held := rule.take(reading, firstReading)
					if !assert.True(t, held, "%s %s at the %s holds what its rule forgives", row.Name, spelling, position) {
						continue
					}
					readings[reversed][row.Name][spelling][position] = taken
				}
			}
		}
	}
}

// forgiveLaterVersion forgives, in a 3.0 document, the warning that a $ref's
// siblings are a later version's construct, which every spelling writing a
// keyword beside a $ref draws and the others do not.
func forgiveLaterVersion(t *testing.T, version string, readings openapitest.Readings[spelledPosition], rows []openapitest.Row) {
	t.Helper()
	if !strings.HasPrefix(version, "3.0") {
		return
	}
	const later = "warning openapi/later-version-construct"
	forgive(t, readings, rows, "Flat", forgiveness{
		applies: openapitest.WritesBesideRef,
		take: func(reading, _ spelledPosition) (spelledPosition, bool) {
			held := slices.Contains(reading.Findings, later)
			reading.Findings = slices.DeleteFunc(slices.Clone(reading.Findings), func(finding string) bool { return finding == later })
			return reading, held
		},
	})
}

// forgiveKeptRef forgives, for the spellings writing ref, a $ref kept
// verbatim, as one to a schema stating nothing, which is no body, is, and the
// one info it draws, which stays where the row's first spelling draws one of
// its own.
func forgiveKeptRef(t *testing.T, readings openapitest.Readings[spelledPosition], rows []openapitest.Row, ref string) {
	t.Helper()
	const info = "info " + diag.DegradedConstruct
	forgive(t, readings, rows, "Flat", forgiveness{
		applies: func(text string) bool { return strings.Contains(text, ref) },
		take: func(reading, first spelledPosition) (spelledPosition, bool) {
			at := slices.Index(reading.Findings, info)
			if reading.View.Kept["openapi:$ref"] != ir.ReasonDegradedLowering || at < 0 {
				return reading, false
			}
			reading.View.Kept = maps.Clone(reading.View.Kept)
			delete(reading.View.Kept, "openapi:$ref")
			if !slices.Contains(first.Findings, info) {
				reading.Findings = slices.Concat(reading.Findings[:at], reading.Findings[at+1:])
			}
			return reading, true
		},
	})
}

// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package openapicases

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/internal/harness"
)

// groupAxis names the axis of the test suite's groups.
const groupAxis = "group"

// groupPath is the path a group's schema is held at, beside the root.
const groupPath = "g.json"

// dialect is the JSON Schema dialect a group's schema is read in, which the
// suite leaves the runner to say.
const dialect = "https://json-schema.org/draft/2020-12/schema"

// groupCases is the product of the test suite's groups holding a valid
// instance, each written as the default of a use of its schema: a product of
// its own, as no construct is written beside a group.
type groupCases struct {
	versions  []version
	groups    []Group
	positions []position
	spellings []string
	// suite is why the vendored test suite did not read, nil where it did.
	suite error
}

// Groups returns the OpenAPI compiler's cases of the test suite's groups, at
// each version reading JSON Schema 2020-12 and each position whose defaults
// the validate pass evaluates. A suite that does not read leaves every case to
// panic with why when written, so no run passes without it.
func Groups() harness.Cases {
	groups, err := SuiteGroups()
	groups = slices.DeleteFunc(groups, func(group Group) bool {
		return !slices.ContainsFunc(group.Tests, func(test Test) bool { return test.Valid })
	})
	return groupCases{
		versions:  slices.DeleteFunc(versions(), func(specVersion version) bool { return !specVersion.dialect }),
		groups:    groups,
		positions: slices.DeleteFunc(positions(), func(casePosition position) bool { return casePosition.carry == nil }),
		spellings: useSpellings(),
		suite:     err,
	}
}

// Axes names the axes: version, group, position and spelling. A group is named
// by its Name with "%" and the "/" no value holds percent-encoded. The gate
// runs the first position alone, the others projecting to it: one validate pass
// evaluates a default at every carrier, so each repeats its findings.
func (c groupCases) Axes() []harness.Axis {
	axes := []harness.Axis{{Name: versionAxis}, {Name: groupAxis}, {Name: positionAxis}, {Name: spellingAxis}}
	for _, specVersion := range c.versions {
		axes[0].Values = append(axes[0].Values, harness.Value{Name: specVersion.name, CoreProjection: specVersion.coreProjection})
	}
	for _, group := range c.groups {
		axes[1].Values = append(axes[1].Values, harness.Value{Name: groupNameEscapes.Replace(group.Name)})
	}
	for _, casePosition := range c.positions {
		value := harness.Value{Name: casePosition.name}
		if casePosition.name != c.positions[0].name {
			value.CoreProjection = c.positions[0].name
		}
		axes[2].Values = append(axes[2].Values, value)
	}
	axes[3].Values = spellingValues(c.spellings)
	return axes
}

// Write returns the case at: the group's schema as a source of its own, each
// schema the group serves held at its URI, and a carrier at the position for
// each valid instance, its use of the schema defaulting to the instance. It
// returns false for indices outside the product. A group the writer cannot
// encode, and a suite that did not read, panic, which CheckCase reports as the
// case's outcome.
func (c groupCases) Write(at []int) (harness.CaseDocument, bool) {
	if c.suite != nil {
		panic(c.suite.Error())
	}
	if len(at) != 4 || !within(at[0], c.versions) || !within(at[1], c.groups) || !within(at[2], c.positions) ||
		!within(at[3], c.spellings) {
		return harness.CaseDocument{}, false
	}
	specVersion, group, casePosition := c.versions[at[0]], &c.groups[at[1]], c.positions[at[2]]
	var uses []object
	var tests []Test
	for _, test := range group.Tests {
		if !test.Valid {
			continue
		}
		use, ok := spell(c.spellings[at[3]], object{{"$ref", groupPath}}, object{{"default", raw(string(test.Data))}}, nil)
		if !ok {
			return harness.CaseDocument{}, false
		}
		uses, tests = append(uses, use), append(tests, test)
	}
	paths, schemas, nodes := casePosition.carry(uses)
	root, err := encode(object{
		{"openapi", specVersion.name},
		{"info", object{{"title", "cases"}, {"version", "1"}}},
		{"paths", paths},
		{"components", object{{"schemas", schemas}}},
	})
	if err == nil {
		var schema []byte
		if schema, err = withDialect(group.Schema); err == nil {
			doc := groupDocument(root, schema, group, tests, nodes)
			doc.Equivalence = c.equivalence(at)
			return doc, true
		}
	}
	panic(fmt.Sprintf("openapicases: case %v: %v", at, err))
}

// within reports whether i indexes of.
func within[T any](i int, of []T) bool { return i >= 0 && i < len(of) }

// groupDocument returns the document of group's case: root, holding a carrier
// of each of tests at its node, and group's schema, held as schema. It compiles
// with the default kind-inference policy, as every other case does. The suite's
// instances are valid against the kind a schema declares, not the one its shape
// keywords imply, so the instance oracle excuses an instance of another kind
// than the node inferred for its schema, and no more (harness's admitted).
func groupDocument(root, schema []byte, group *Group, tests []Test, nodes []string) harness.CaseDocument {
	doc := harness.CaseDocument{
		Sources: []compilers.Source{{Path: specPath, Data: root}, {Path: groupPath, Data: schema}},
		Options: map[string]string{"allow-external-refs": "true"},
	}
	for _, uri := range slices.Sorted(maps.Keys(group.External)) {
		doc.Sources = append(doc.Sources, compilers.Source{Path: uri, Data: group.External[uri]})
	}
	for i, test := range tests {
		doc.Instances = append(doc.Instances, harness.Instance{Node: nodes[i], Valid: true, Name: test.Description})
	}
	return doc
}

// withDialect returns schema with a "$schema" member naming dialect first,
// where schema is an object writing none. A schema that is no object, such as
// a boolean one, and one naming its own dialect are returned as they are.
func withDialect(schema jsontext.Value) ([]byte, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(schema))
	open, err := dec.ReadToken()
	if err != nil {
		return nil, err
	}
	if open.Kind() != '{' {
		return schema, nil
	}
	members := object{{"$schema", dialect}}
	for dec.PeekKind() != '}' {
		tok, err := dec.ReadToken()
		if err != nil {
			return nil, err
		}
		name := tok.String() // before the next read voids tok
		value, err := dec.ReadValue()
		if err != nil {
			return nil, err
		}
		if name == "$schema" {
			return schema, nil
		}
		members = append(members, member{name, raw(string(value))})
	}
	return encode(members)
}

// carryProperties writes each use as the property "t<i>" of the case's
// component.
func carryProperties(uses []object) (object, object, []string) {
	properties := make(object, len(uses))
	nodes := make([]string, len(uses))
	for i, use := range uses {
		name := "t" + strconv.Itoa(i)
		properties[i] = member{name, use}
		nodes[i] = "property/openapi/components/schemas/" + caseSchema + "/properties/" + name
	}
	return nil, object{{caseSchema, object{{"type", "object"}, {"properties", properties}}}}, nodes
}

// carryParameters writes each use as the schema of the query parameter
// "q<i>" of the case's operation.
func carryParameters(uses []object) (object, object, []string) {
	params := make([]any, len(uses))
	nodes := make([]string, len(uses))
	for i, use := range uses {
		name := "q" + strconv.Itoa(i)
		params[i] = object{{"name", name}, {"in", "query"}, {"schema", use}}
		nodes[i] = "parameter/openapi/paths/" + casePathToken + "/get/parameters/" + name + "/query"
	}
	paths, schemas := atCasePath(object{{"get", object{{"parameters", params}, {"responses", okResponses}}}})
	return paths, schemas, nodes
}

// carryHeaders writes each use as the schema of the header "H<i>" of the case's
// response.
func carryHeaders(uses []object) (object, object, []string) {
	headers := make(object, len(uses))
	nodes := make([]string, len(uses))
	for i, use := range uses {
		name := "H" + strconv.Itoa(i)
		headers[i] = member{name, object{{"schema", use}}}
		nodes[i] = "property/openapi/paths/" + casePathToken + "/get/responses/200/headers/" + name
	}
	paths, schemas := atCasePath(response(member{"headers", headers}))
	return paths, schemas, nodes
}

// casePathToken is casePath as one JSON Pointer reference token (RFC 6901).
var casePathToken = strings.NewReplacer("~", "~0", "/", "~1").Replace(casePath)

// groupNameEscapes percent-encodes the "%" and "/" a group's name may hold, for
// its axis value's name, built once: a strings.Replacer is safe for concurrent
// use.
var groupNameEscapes = strings.NewReplacer("%", "%25", "/", "%2F")

// equivalence is what the case at, a group's uses in one spelling, must equal:
// the same uses in its partner spelling, each relocated beneath the carriers
// its position writes, and nil for wrap, the spelling the others equal.
func (c groupCases) equivalence(at []int) *harness.EquivalenceSpec {
	partner, rule, ok := partnerOf(c.spellings[at[3]])
	if !ok {
		return nil
	}
	to := slices.Clone(at)
	to[3] = slices.Index(c.spellings, partner)
	return &harness.EquivalenceSpec{To: to, Rule: rulePrefix + rule, Relocate: relocation(carriersOf(c.positions[at[2]]))}
}

// carriersOf is the pointer every carrier casePosition writes for a group lies
// beneath: its own schema's pointer less that schema and the carrier's name or
// index.
func carriersOf(casePosition position) string {
	at := strings.TrimSuffix(casePosition.pointer, "/schema")
	return at[:strings.LastIndex(at, "/")+1]
}

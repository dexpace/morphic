// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package openapicases

import (
	"fmt"
	"slices"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/internal/harness"
)

// The axes' names, in their order, and the values every axis but version,
// target, construct and position takes.
const (
	versionAxis   = "version"
	targetAxis    = "target"
	constructAxis = "construct"
	secondAxis    = "second"
	positionAxis  = "position"
	spellingAxis  = "spelling"

	// none is the construct, and the second construct, a case leaves out.
	none = "none"
	// otherMark marks a construct's other value: "minLength~" writes the second.
	otherMark = "~"
	// inline writes a target's baseSchema, the construct merged in, at the position.
	inline = "inline"
)

// specPath is the path every case's one source is held at.
const specPath = "openapi.json"

// version is an OpenAPI version a case is written at: its name, the core
// version a finding at it is baselined under, and whether its schemas read
// JSON Schema 2020-12.
type version struct {
	name, coreProjection string
	dialect              bool
}

// versions returns the versions, in the order the version axis lists them.
func versions() []version {
	return []version{{name: "3.0.3"}, {name: "3.1.0", dialect: true}, {name: "3.2.0", coreProjection: "3.1.0", dialect: true}}
}

// spellings returns the spellings, in the order the spelling axis lists them.
func spellings() []string {
	return []string{
		inline, beside, wrap, entry, entryFirst, nested, besideEntry,
		keywordOnEntry, bothOnEntries, kindOnEntry,
		secondOnEntry, constructOnEntry, inlineSecondOnEntry, inlineConstructOnEntry,
	}
}

// cases is the OpenAPI product: the tables each axis lists the values of.
type cases struct {
	versions   []version
	targets    []target
	constructs []construct
	seconds    []second
	positions  []position
	spellings  []string
}

// New returns the OpenAPI compiler's schema cases.
func New() harness.Cases {
	return cases{
		versions: versions(), targets: targets(), constructs: constructs(), seconds: seconds(),
		positions: positions(), spellings: spellings(),
	}
}

// Axes names the axes: version, target, construct (none, then each keyword
// and its other value), second construct, position and spelling.
func (c cases) Axes() []harness.Axis {
	axes := []harness.Axis{{Name: versionAxis}, {Name: targetAxis}, {Name: constructAxis}, {Name: secondAxis},
		{Name: positionAxis}, {Name: spellingAxis}}
	for _, specVersion := range c.versions {
		axes[0].Values = append(axes[0].Values, harness.Value{Name: specVersion.name, CoreProjection: specVersion.coreProjection})
	}
	for _, schemaTarget := range c.targets {
		axes[1].Values = append(axes[1].Values, harness.Value{Name: schemaTarget.name, CoreProjection: narrowed(schemaTarget.name)})
	}
	axes[2].Values = append(axes[2].Values, harness.Value{Name: none})
	for _, row := range c.constructs {
		axes[2].Values = append(axes[2].Values, harness.Value{Name: row.keyword}, harness.Value{Name: row.keyword + otherMark})
	}
	for _, sec := range c.seconds {
		axes[3].Values = append(axes[3].Values, harness.Value{Name: sec.name, CoreProjection: secondCoreProjection(sec.name)})
	}
	for _, casePosition := range c.positions {
		axes[4].Values = append(axes[4].Values, harness.Value{Name: casePosition.name})
	}
	axes[5].Values = spellingValues(c.spellings)
	return axes
}

// secondCoreProjection returns the core value a second construct is baselined
// under: none, as the gate runs a construct alone and a nightly run writes a
// second beside it.
func secondCoreProjection(name string) string {
	if name == none {
		return ""
	}
	return none
}

// coreValues returns a core value of each name.
func coreValues(of []string) []harness.Value {
	values := make([]harness.Value, len(of))
	for i, n := range of {
		values[i] = harness.Value{Name: n}
	}
	return values
}

// spellingValues returns a value of each spelling, the gate running all but
// entryFirst, which repeats entry's findings, and the split-constructs
// spellings, which write two constructs at full alone.
func spellingValues(of []string) []harness.Value {
	values := coreValues(of)
	coreProjection := map[string]string{
		entryFirst:             entry,
		secondOnEntry:          wrap,
		constructOnEntry:       entry,
		inlineSecondOnEntry:    keywordOnEntry,
		inlineConstructOnEntry: keywordOnEntry,
	}
	for i, n := range of {
		values[i].CoreProjection = coreProjection[n]
	}
	return values
}

// Write returns the document at one value index per axis, and false where the
// combination writes nothing: a position its version lacks, a construct or a
// second its version lacks or that does not apply to its target (unit), a
// spelling that moves no such keyword or writes another's document (spelt), or
// indices outside the product. A table the writer cannot encode panics, which
// CheckCase reports as the case's outcome.
func (c cases) Write(at []int) (harness.CaseDocument, bool) {
	if !c.holds(at) {
		return harness.CaseDocument{}, false
	}
	specVersion, schemaTarget, casePosition, s := c.versions[at[0]], c.targets[at[1]], c.positions[at[4]], c.spellings[at[5]]
	if !casePosition.span.holds(specVersion) {
		return harness.CaseDocument{}, false
	}
	fragment, ok := c.unit(at, specVersion, schemaTarget)
	if !ok {
		return harness.CaseDocument{}, false
	}
	use, ok := c.spelt(fragment, s, schemaTarget, specVersion)
	if !ok {
		return harness.CaseDocument{}, false
	}

	paths, schemas := casePosition.place(use)
	if !isInlineBaseSpelling(s) {
		schemas = append(schemas, member{targetSchema, schemaTarget.baseSchema})
	}
	data, err := encode(object{
		{"openapi", specVersion.name},
		{"info", object{{"title", "cases"}, {"version", "1"}}},
		{"paths", paths},
		{"components", object{{"schemas", append(schemas, fragment.components...)}}},
	})
	if err != nil {
		panic(fmt.Sprintf("openapicases: case %v: %v", at, err))
	}
	doc := harness.CaseDocument{
		Sources:     []compilers.Source{{Path: specPath, Data: data}},
		Options:     optionsFor(fragment),
		Equivalence: c.equivalence(at, fragment),
	}
	if doc.Equivalence != nil && at[2] > 0 && at[3] > 0 {
		doc.Equivalence.Parts = c.parts(at)
	}
	c.neighbours(&doc, specVersion, schemaTarget, fragment, at)
	return doc, true
}

// optionsFor returns the compiler options a case writing fragment compiles
// under: for a type admitting null, the nullable-inference policy off. The
// policy reads such a type beside a $ref as admitting null for the whole
// reference, and beside an allOf conjoins it with the rest, as the standard
// does (docs/compilers/openapi.md#nullable), so only with it off are the
// spellings one; off, each reads the keyword as its version defines it.
func optionsFor(fragment keywordFragment) map[string]string {
	if slices.ContainsFunc(fragment.members, func(objectMember member) bool {
		values, ok := objectMember.value.([]any)
		return objectMember.name == "type" && ok && slices.Contains(values, any("null"))
	}) {
		return map[string]string{"nullable-inference": "false"}
	}
	return nil
}

// parts returns the cases writing alone each keyword the case at writes in one
// unit or split across the outer schema and an entry, the rest alike: its
// construct with no second, and its second with no construct, which for a
// second named as a construct row is that row's case.
func (c cases) parts(at []int) [][]int {
	first := slices.Concat(at[:3], []int{0}, at[4:])
	second := slices.Concat(at[:2], []int{0}, at[3:])
	if row := c.rowOf(at[3]); row >= 0 {
		second[2], second[3] = 1+2*row, 0
	}
	switch c.spellings[at[5]] {
	case secondOnEntry:
		first[5], second[5] = slices.Index(c.spellings, wrap), slices.Index(c.spellings, entry)
	case constructOnEntry:
		first[5], second[5] = slices.Index(c.spellings, entry), slices.Index(c.spellings, wrap)
	case inlineSecondOnEntry:
		first[5], second[5] = slices.Index(c.spellings, inline), slices.Index(c.spellings, keywordOnEntry)
	case inlineConstructOnEntry:
		first[5], second[5] = slices.Index(c.spellings, keywordOnEntry), slices.Index(c.spellings, inline)
	}
	return [][]int{first, second}
}

// unit returns what the case at writes in one unit on schemaTarget at
// specVersion: its construct's members then its second's, the components they
// name, the second's entries and where the unit is written, the stricter of the
// two, and false where either writes nothing. A row's second beside no
// construct is that row's case, which writes it.
func (c cases) unit(at []int, specVersion version, schemaTarget target) (keywordFragment, bool) {
	members, components, ok := c.construct(at[2], specVersion, schemaTarget)
	if !ok {
		return keywordFragment{}, false
	}
	sec, ok := c.secondAt(at[3], specVersion, schemaTarget)
	if !ok || (sec.row >= 0 && at[2] == 0) || !c.fits(at, sec, members, schemaTarget) {
		return keywordFragment{}, false
	}
	return keywordFragment{
		members:    slices.Concat(members, sec.members),
		components: slices.Concat(components, sec.components),
		entries:    sec.entries,
		row:        -1,
		firstCount: len(members),
		placement:  max(c.placementScopeAt(at[2]), sec.placement),
	}, true
}

// neighbours names, in doc, the cases the presence oracle compares the case at,
// writing fragment, with: the case leaving the construct out, and, for a
// keyword something carries there or one the target's baseSchema writes
// already, which it replaces (CaseDocument.Replaces), its other value. The
// none construct and a keyword's other value name none. Leaving the construct
// out maps split-constructs spellings to the remaining construct's spelling,
// empty entry spellings to wrap, inline allOf-split spellings without a row
// second to inline, and row seconds to that row's case; one in another
// spelling is compared relocated (CaseDocument.RelocateAbsent).
func (c cases) neighbours(doc *harness.CaseDocument, specVersion version, schemaTarget target, fragment keywordFragment, at []int) {
	if at[2] == 0 || (at[2]-1)%2 != 0 {
		return
	}
	row := c.constructs[(at[2]-1)/2]
	doc.Absent = slices.Concat(at[:2], []int{0}, at[3:])
	secondRow := c.rowOf(at[3])
	if secondRow >= 0 {
		doc.Absent[2], doc.Absent[3] = 1+2*secondRow, 0 // the row's second alone is the row's case
	}
	doc.Absent[5] = c.absentSpelling(c.spellings[at[5]], at[3], secondRow, specVersion, schemaTarget)
	reason := row.reason
	if reason == "" && row.noEffectReason != nil {
		reason = row.noEffectReason(schemaTarget, fragment, c.spellings[at[5]])
	}
	doc.Carried, doc.Reason = reason == "", reason
	doc.Replaces = slices.ContainsFunc(schemaTarget.baseSchema, func(objectMember member) bool { return objectMember.name == row.keyword })
	if doc.Carried || doc.Replaces {
		doc.Other = slices.Concat(at[:2], []int{at[2] + 1}, at[3:])
	}
	doc.RelocateAbsent = doc.Absent[5] != at[5] && doc.Equivalence != nil && !doc.Replaces
}

// absentSpelling returns the spelling index of the case leaving the construct
// out of a case written in spelling beside secondIndex (row >= 0 when
// secondIndex names a construct row).
func (c cases) absentSpelling(spelling string, secondIndex, row int, specVersion version, schemaTarget target) int {
	facts := spellingTable[spelling]
	switch {
	case facts.absent != "":
		return slices.Index(c.spellings, facts.absent)
	case row >= 0:
		return slices.Index(c.spellings, spelling)
	case facts.kind == inlineAllOfSplitKind:
		return slices.Index(c.spellings, inline)
	case facts.writesWrapEmpty:
		if secondFragment, _ := c.secondAt(secondIndex, specVersion, schemaTarget); len(secondFragment.members) == 0 {
			return slices.Index(c.spellings, wrap) // an entry saying nothing writes wrap's document
		}
	}
	return slices.Index(c.spellings, spelling)
}

// holds reports whether at names a case of c: one index per axis, each within
// its axis.
func (c cases) holds(at []int) bool {
	lengths := []int{len(c.versions), len(c.targets), 1 + 2*len(c.constructs), len(c.seconds), len(c.positions),
		len(c.spellings)}
	if len(at) != len(lengths) {
		return false
	}
	for k, n := range lengths {
		if at[k] < 0 || at[k] >= n {
			return false
		}
	}
	return true
}

// construct returns the members the construct at index i of the construct axis
// merges into schemaTarget's baseSchema at specVersion, and the components it
// names, or false where specVersion lacks it or it does not apply to
// schemaTarget. Index 0 is none, which writes nothing.
func (c cases) construct(i int, specVersion version, schemaTarget target) (object, object, bool) {
	if i == 0 {
		return nil, nil, true
	}
	row := c.constructs[(i-1)/2]
	if !row.span.holds(specVersion) || !row.appliesToTarget(schemaTarget) {
		return nil, nil, false
	}
	return row.values(schemaTarget, specVersion)[(i-1)%2], row.components, true
}

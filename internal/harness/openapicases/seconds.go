// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package openapicases

import (
	"fmt"
	"slices"
)

// secondSchema is the component the secondRef second construct names.
const secondSchema = "S"

// second is a keyword a case writes beside its construct, in the same unit, or
// split across the outer schema and an entry under a split-constructs spelling.
// One named as a construct row writes that row's first value, applying to the
// row's targets and written at its versions and spellings, so the case writing
// it beside no construct is the row's own case and writes nothing. One named as
// no row writes what own writes.
type second struct {
	// own returns what a second of no row writes on schemaTarget at
	// specVersion, and false where it does not apply to schemaTarget.
	own func(schemaTarget target, specVersion version) (keywordFragment, bool)
	// excludes are the constructs the second is not written beside, and why.
	excludes map[string]string
	name     string
	// restates is true of a second saying what schemaTarget's baseSchema says
	// already, so inline, writing that baseSchema, writes nothing more.
	restates bool
}

// seconds returns the second constructs, in the order the second axis lists
// them: none, then keywords a schema commonly writes beside another.
func seconds() []second {
	return []second{
		{name: none},
		{name: "targetType", own: targetType, restates: true},
		{name: "description"},
		{name: "default"},
		{name: "readOnly", excludes: map[string]string{
			"writeOnly": "a schema read-only and write-only at once, which 3.0 forbids",
		}},
		{name: "enum", excludes: map[string]string{
			"type": "a type its value already says, as the union's type, or contradicts, as its other",
		}},
		{name: "properties"},
		{name: "additionalProperties"},
		{name: "oneOf"},
		{name: "secondRef", own: secondRef, excludes: map[string]string{
			"$id": "the base the second $ref resolves against, so it names nothing (docs/compilers/openapi.md#references)",
		}},
		{name: "nullable"},
		{name: "typeNull", own: typeNull},
	}
}

// typeOf returns the type schemaTarget's baseSchema writes, and false for a
// target writing none.
func typeOf(schemaTarget target) (any, bool) {
	i := slices.IndexFunc(schemaTarget.baseSchema, func(objectMember member) bool { return objectMember.name == "type" })
	if i < 0 {
		return nil, false
	}
	return schemaTarget.baseSchema[i].value, true
}

// targetType restates schemaTarget's type beside the construct.
func targetType(schemaTarget target, _ version) (keywordFragment, bool) {
	typ, ok := typeOf(schemaTarget)
	return keywordFragment{members: object{{"type", typ}}}, ok
}

// typeNull is from 3.1 the spelling of a nullable schemaTarget, its type and
// "null"; before it a type is one name, and the nullable second says it.
func typeNull(schemaTarget target, specVersion version) (keywordFragment, bool) {
	typ, ok := typeOf(schemaTarget)
	if !ok || !specVersion.dialect {
		return keywordFragment{}, false
	}
	return keywordFragment{members: object{{"type", []any{typ, "null"}}}}, true
}

// secondRef is an allOf entry naming, by a second $ref, a schema saying what
// schemaTarget says, so the use holds every instance schemaTarget does. It
// follows the target's reference in every spelling (keywordFragment.entries).
func secondRef(schemaTarget target, _ version) (keywordFragment, bool) {
	ref := object{{"$ref", "#/components/schemas/" + secondSchema}}
	return keywordFragment{entries: []any{ref}, components: object{{secondSchema, schemaTarget.baseSchema}}}, true
}

// keywordFragment is what a second writes beside a construct, or a case in one
// unit: its members, the components they name, the index of the construct row
// whose first value it is (-1 for a second of no row), how many members a
// case's construct writes before its second's, and its placementScope.
// entries are allOf entries naming schemas by $ref, written right after the
// target's reference so mixins keep their source order
// (docs/compilers/openapi.md#allof-classification).
type keywordFragment struct {
	members, components object
	entries             []any
	row                 int
	firstCount          int
	placement           placementScope
}

// names returns the members' names, and allOf where f writes entries.
func (f keywordFragment) names() []string {
	out := make([]string, 0, len(f.members)+1)
	for _, objectMember := range f.members {
		out = append(out, objectMember.name)
	}
	if len(f.entries) > 0 {
		out = append(out, "allOf")
	}
	return out
}

// secondAt returns what the second at index j of the second axis writes on
// schemaTarget at specVersion, and false where it writes nothing there: at a
// version or a target projecting to another, whose findings beside a second
// repeat that one's, as they do with none; where its row does not apply to
// schemaTarget or specVersion lacks it; where own writes nothing for
// schemaTarget.
func (c cases) secondAt(j int, specVersion version, schemaTarget target) (keywordFragment, bool) {
	sec := c.seconds[j]
	if sec.name != none && (specVersion.coreProjection != "" || narrowed(schemaTarget.name) != "") {
		return keywordFragment{}, false
	}
	out := keywordFragment{row: c.rowOf(j)}
	switch {
	case out.row >= 0:
		row := c.constructs[out.row]
		if !row.span.holds(specVersion) || !row.appliesToTarget(schemaTarget) {
			return keywordFragment{}, false
		}
		out.members, out.components, out.placement = row.values(schemaTarget, specVersion)[0], row.components, row.placement
	case sec.own != nil:
		var ok bool
		if out, ok = sec.own(schemaTarget, specVersion); !ok {
			return keywordFragment{}, false
		}
		out.row = -1
	default:
	}
	return out, true
}

// fits reports whether the case at can write sec, its second, beside first, its
// construct's members, on schemaTarget: not beside a construct the second
// excludes, nor writing a keyword first writes, nor writing the document the
// case swapping the two writes (duplicatesSwapped); and at a spelling writing
// baseSchema neither restating schemaTarget's baseSchema nor, as a row's value,
// replacing a member of it, so the merged document still says which keyword is
// the second.
func (c cases) fits(at []int, sec keywordFragment, first object, schemaTarget target) bool {
	if at[2] > 0 {
		if _, excluded := c.seconds[at[3]].excludes[c.constructs[(at[2]-1)/2].keyword]; excluded {
			return false
		}
	}
	if slices.ContainsFunc(sec.names(), func(name string) bool { return slices.ContainsFunc(first, named(name)) }) {
		return false
	}
	spelling := c.spellings[at[5]]
	if c.duplicatesSwapped(at, spelling, sec, first, schemaTarget) {
		return false
	}
	if !isInlineBaseSpelling(spelling) {
		return true
	}
	replaces := slices.ContainsFunc(sec.members, func(objectMember member) bool {
		return slices.ContainsFunc(schemaTarget.baseSchema, sameName(objectMember))
	})
	return !c.seconds[at[3]].restates && (sec.row < 0 || !replaces)
}

// duplicatesSwapped reports whether the case at would write the same document
// as the case swapping construct and second: in constructOnEntry and
// inlineConstructOnEntry where both are row seconds at first value (unless
// inline's replacement filter excludes the swapped case), and in 3.0
// kindOnEntry where nullable moves into the entry beside type.
func (c cases) duplicatesSwapped(at []int, spelling string, secondFragment keywordFragment, firstMembers object, schemaTarget target) bool {
	if at[2] == 0 || (at[2]-1)%2 != 0 || secondFragment.row < 0 {
		return false
	}
	keyword := c.constructs[(at[2]-1)/2].keyword
	if spelling == kindOnEntry && keyword == "nullable" {
		return true
	}
	if spelling != constructOnEntry && spelling != inlineConstructOnEntry {
		return false
	}
	isRowSecond := slices.ContainsFunc(c.seconds, func(other second) bool { return other.own == nil && other.name == keyword })
	if !isRowSecond {
		return false
	}
	if spelling == inlineConstructOnEntry && slices.ContainsFunc(firstMembers, func(objectMember member) bool {
		return slices.ContainsFunc(schemaTarget.baseSchema, sameName(objectMember))
	}) {
		return false
	}
	return true
}

// rowOf returns the index in c.constructs of the row the second at index j
// is named as, -1 for none or a second writing its own members. A second
// naming no row and writing nothing of its own panics, which CheckCase reports
// as the case's outcome.
func (c cases) rowOf(j int) int {
	sec := c.seconds[j]
	if sec.name == none || sec.own != nil {
		return -1
	}
	i := slices.IndexFunc(c.constructs, func(row construct) bool { return row.keyword == sec.name })
	if i < 0 {
		panic(fmt.Sprintf("openapicases: second construct %q names no construct row and writes nothing", sec.name))
	}
	return i
}

// sameName returns the predicate of a member named as objectMember is.
func sameName(objectMember member) func(member) bool { return named(objectMember.name) }

// named returns the predicate of a member named name.
func named(name string) func(member) bool {
	return func(objectMember member) bool { return objectMember.name == name }
}

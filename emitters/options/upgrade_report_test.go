// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/options"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/pathquote"
)

// orderRepeats is how often a test repeats what a map's order could change: a
// fault two orders tell apart passes every repeat once in 2^127 runs.
const orderRepeats = 128

// unwritten is what the report says of a side whose encoding holds nothing.
const unwritten = "no default, or a false, zero or empty one,"

// reported returns the info finding the upgrade report writes for one moved
// default.
func reported(message string) ir.Diagnostic {
	return ir.NewDiagnostic(ir.SeverityInfo, behindCode, message, ir.Provenance{Source: ir.NoSource})
}

// line is the finding reporting one default as before under version 1 and
// after under version 2.
func line(pointer, before, after string) ir.Diagnostic {
	return lineBetween(1, 2, pointer, before, after)
}

// lineBetween is line for a configuration stating version stated of a schema
// whose last version is last.
func lineBetween(stated, last int, pointer, before, after string) ir.Diagnostic {
	return reported(fmt.Sprintf("%q: %s at options version %d, the one stated, and %s at version %d, the current one",
		pointer, before, stated, after, last))
}

// reportOf returns the upgrade report of a configuration setting nothing whose
// two versions hold first and second.
func reportOf[T any](t *testing.T, first, second T) []ir.Diagnostic {
	t.Helper()
	schema := options.Schema[T]{Versions: []options.Version[T]{{Defaults: first}, {Defaults: second}}}
	_, _, report, err := options.Decode(schema, []byte(`{"version":1}`), behindCode)
	require.NoError(t, err)
	return report
}

// reportedPointers returns the JSON pointer each finding of report names,
// holding each to the report's code, severity and place.
func reportedPointers(t *testing.T, report []ir.Diagnostic) []string {
	t.Helper()
	pointers := make([]string, 0, len(report))
	for _, finding := range report {
		assert.Equal(t, behindCode, finding.Code)
		assert.Equal(t, ir.SeverityInfo, finding.Severity)
		assert.Equal(t, ir.NoSource, finding.Provenance.Source)
		quoted, err := strconv.QuotedPrefix(finding.Message)
		require.NoError(t, err)
		pointer, err := strconv.Unquote(quoted)
		require.NoError(t, err)
		pointers = append(pointers, pointer)
	}
	return pointers
}

func TestDecode_ReportsEachUnsetSettingWhoseDefaultMoved(t *testing.T) {
	t.Parallel()
	value, stated, report, err := options.Decode(twoVersions(), []byte(`{"version":1}`), behindCode)
	require.NoError(t, err)
	assert.Equal(t, 1, stated)
	assert.Empty(t, cmp.Diff(firstSettings(), value), "the report moves no default into the value (-want +got)")
	want := []ir.Diagnostic{
		reported(`"/name": the default "\"first\"" at options version 1, the one stated, ` +
			`and the default "\"second\"" at version 2, the current one`),
		reported(`"/raw/b": the default "0" at options version 1, the one stated, ` +
			`and the default "2" at version 2, the current one`),
		reported(`"/rows/b": no default, or a false, zero or empty one, at options version 1, the one stated, ` +
			`and the default "\"2\"" at version 2, the current one`),
	}
	assert.Empty(t, cmp.Diff(want, report), "(-want +got)")
}

func TestDecode_ReportsNoSettingTheConfigurationSets(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		raw  string
		want []string
	}{
		{name: "a string", raw: `{"version":1,"name":"set"}`, want: []string{"/raw/b", "/rows/b"}},
		{name: "a map entry, the others reported", raw: `{"version":1,"rows":{"b":"own"}}`,
			want: []string{"/name", "/raw/b"}},
		{name: "a map entry the defaults do not move", raw: `{"version":1,"rows":{"a":"own"}}`,
			want: []string{"/name", "/raw/b", "/rows/b"}},
		{name: "raw JSON, replaced whole", raw: `{"version":1,"raw":{"a":1}}`, want: []string{"/name", "/rows/b"}},
		{name: "every moved setting", raw: `{"version":1,"name":"set","raw":{},"rows":{"b":"own"}}`, want: []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, _, report, err := options.Decode(twoVersions(), []byte(tc.raw), behindCode)
			require.NoError(t, err)
			assert.Equal(t, tc.want, reportedPointers(t, report))
		})
	}
}

func TestDecode_ReportsNothingAtTheCurrentVersion(t *testing.T) {
	t.Parallel()
	_, stated, report, err := options.Decode(twoVersions(), []byte(`{"version":2}`), behindCode)
	require.NoError(t, err)
	assert.Equal(t, 2, stated)
	assert.Nil(t, report)
}

// TestDecode_ReportsWhatMovedByTheLastVersion holds the report to the last
// version's defaults, whatever a version between the stated one and it holds.
func TestDecode_ReportsWhatMovedByTheLastVersion(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		defaults [3]int
		stated   int
		want     []ir.Diagnostic
	}{
		{"moved by the last version alone", [3]int{1, 1, 3}, 1,
			[]ir.Diagnostic{lineBetween(1, 3, "/f", `the default "1"`, `the default "3"`)}},
		{"moved twice, reported once", [3]int{1, 2, 3}, 1,
			[]ir.Diagnostic{lineBetween(1, 3, "/f", `the default "1"`, `the default "3"`)}},
		{"moved and moved back", [3]int{1, 2, 1}, 1, nil},
		{"moved before the stated version", [3]int{1, 3, 3}, 2, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var schema options.Schema[member[int]]
			for _, number := range tc.defaults {
				schema.Versions = append(schema.Versions, options.Version[member[int]]{Defaults: member[int]{F: number}})
			}
			_, _, report, err := options.Decode(schema, fmt.Appendf(nil, `{"version":%d}`, tc.stated), behindCode)
			require.NoError(t, err)
			assert.Empty(t, cmp.Diff(tc.want, report, cmpopts.EquateEmpty()), "(-want +got)")
		})
	}
}

func TestDecode_ReportsASettingAMigrationRenamedUnderItsCurrentName(t *testing.T) {
	t.Parallel()
	var ran []int
	_, _, report, err := options.Decode(migrating(&ran), []byte(`{"version":1}`), behindCode)
	require.NoError(t, err)
	assert.Equal(t, []string{"/name", "/raw/b", "/rows/b"}, reportedPointers(t, report))

	ran = nil
	_, _, report, err = options.Decode(migrating(&ran), []byte(`{"version":1,"title":"old"}`), behindCode)
	require.NoError(t, err)
	assert.Equal(t, []string{"/raw/b", "/rows/b"}, reportedPointers(t, report),
		"a setting written under its old name is set under its new one")
}

// ordered is a configuration whose map keys and raw JSON tell the report's
// order from an order of escaped pointers.
type ordered struct {
	Rows map[string]string `json:"rows,omitempty"`
	Raw  jsontext.Value    `json:"raw,omitempty"`
}

func TestDecode_OrdersTheReportByUnescapedSegments(t *testing.T) {
	t.Parallel()
	schema := options.Schema[ordered]{Versions: []options.Version[ordered]{
		{Defaults: ordered{Raw: jsontext.Value(`"leaf"`)}},
		{Defaults: ordered{
			// Unescaped, "a" < "a/b" < "a0" < "a~"; escaped, "a" < "a0" <
			// "a~0" < "a~1b", which puts "a/b" last.
			Rows: map[string]string{"a0": "3", "a~": "4", "a/b": "2", "a": "1"},
			Raw:  jsontext.Value(`{"x":{"y":1}}`),
		}},
	}}
	want := []string{"/raw", "/rows/a", "/rows/a~1b", "/rows/a0", "/rows/a~0"}

	var first []ir.Diagnostic
	for range orderRepeats {
		_, _, report, err := options.Decode(schema, []byte(`{"version":1}`), behindCode)
		require.NoError(t, err)
		assert.Equal(t, want, reportedPointers(t, report))
		if first == nil {
			first = report
			continue
		}
		assert.Empty(t, cmp.Diff(first, report), "the report reads alike on every run (-first +report)")
	}
}

// TestDecode_EscapesPointerTokens holds the report's pointers to RFC 6901
// escaping: '~' as "~0", '/' as "~1", empty segments kept, and multi-byte
// UTF-8 preserved.
func TestDecode_EscapesPointerTokens(t *testing.T) {
	t.Parallel()
	schema := options.Schema[ordered]{Versions: []options.Version[ordered]{
		{Defaults: ordered{}},
		{Defaults: ordered{
			Rows: map[string]string{"": "empty", "a/b": "slash", "a~b": "tilde", "~/": "both", "~1": "escaped", "é": "utf8"},
			Raw:  jsontext.Value(`{"a/b":{"c~d":1}}`),
		}},
	}}
	_, _, report, err := options.Decode(schema, []byte(`{"version":1}`), behindCode)
	require.NoError(t, err)
	want := []string{
		"/raw/a~1b/c~0d",
		"/rows/",
		"/rows/a~1b",
		"/rows/a~0b",
		"/rows/~0~1",
		"/rows/~01",
		"/rows/é",
	}
	assert.Equal(t, want, reportedPointers(t, report))
}

func TestDecode_ReportsSiblingsAtEveryDepth(t *testing.T) {
	t.Parallel()
	schema := options.Schema[ordered]{Versions: []options.Version[ordered]{
		{Defaults: ordered{Raw: jsontext.Value(`{"a":{"b":{"c":{"x":1},"d":2,"e":3}}}`)}},
		{Defaults: ordered{Raw: jsontext.Value(`{"a":{"b":{"c":{"x":9},"d":4,"e":3,"f":5}}}`)}},
	}}
	_, _, report, err := options.Decode(schema, []byte(`{"version":1}`), behindCode)
	require.NoError(t, err)
	want := []ir.Diagnostic{
		reported(`"/raw/a/b/c/x": the default "1" at options version 1, the one stated, ` +
			`and the default "9" at version 2, the current one`),
		reported(`"/raw/a/b/d": the default "2" at options version 1, the one stated, ` +
			`and the default "4" at version 2, the current one`),
		reported(`"/raw/a/b/f": no default, or a false, zero or empty one, at options version 1, the one stated, ` +
			`and the default "5" at version 2, the current one`),
	}
	assert.Empty(t, cmp.Diff(want, report), "(-want +got)")
}

// fragile encodes as its text unless that text is "refused", which a
// configuration can write and no encoder writes back.
type fragile string

// errFragile is what fragile's encoder refuses with.
var errFragile = errors.New("fragile refuses to encode")

// MarshalJSON writes fragile's text, refusing "refused".
func (value fragile) MarshalJSON() ([]byte, error) {
	if value == "refused" {
		return nil, errFragile
	}
	return json.Marshal(string(value))
}

// apart is a configuration that encodes unless both its members are set, as a
// default and a configuration can each set one.
type apart struct {
	First  bool `json:"first,omitzero"`
	Second bool `json:"second,omitzero"`
}

// MarshalJSON writes apart by its fields, refusing both set.
func (value apart) MarshalJSON() ([]byte, error) {
	if value.First && value.Second {
		return nil, errFragile
	}
	type plain apart
	return json.Marshal(plain(value))
}

// TestDecode_RefusesAReportEitherDecodeOfWhichDoesNotEncode holds the report to
// the error of the one decode that does not encode, the stated version's or the
// current one's.
func TestDecode_RefusesAReportEitherDecodeOfWhichDoesNotEncode(t *testing.T) {
	t.Parallel()
	set, unset := options.Version[apart]{Defaults: apart{First: true}}, options.Version[apart]{}
	for name, versions := range map[string][]options.Version[apart]{"the stated": {set, unset}, "the current": {unset, set}} {
		_, _, report, err := options.Decode(options.Schema[apart]{Versions: versions}, []byte(`{"version":1,"second":true}`), behindCode)
		require.ErrorIs(t, err, errFragile, name)
		assert.Empty(t, report, name)
	}
}

func TestDecode_RefusesAReportItCannotEncode(t *testing.T) {
	t.Parallel()
	schema := options.Schema[member[fragile]]{Versions: []options.Version[member[fragile]]{
		{Defaults: member[fragile]{F: "one"}},
		{Defaults: member[fragile]{F: "two"}},
	}}
	got, stated, report, err := options.Decode(schema, []byte(`{"version":1,"f":"refused"}`), behindCode)
	require.ErrorIs(t, err, errFragile, "never a report with a hole")
	assert.EqualError(t, err, `upgrade report from options version 1: "/f": fragile refuses to encode`,
		"a value neither decode encodes is named once")
	assert.Zero(t, stated)
	assert.Empty(t, report)
	assert.Empty(t, cmp.Diff(member[fragile]{}, got), "(-want +got)")

	got, _, _, err = options.Decode(schema, []byte(`{"version":2,"f":"refused"}`), behindCode)
	require.NoError(t, err, "at the last version no report is encoded")
	assert.Equal(t, fragile("refused"), got.F)
}

// TestDecode_QuotesAPointerAsPathquoteDoes holds the pointer a finding
// names to what pathquote.Quote makes of the whole of it, across the bound,
// with an escape, a multi-byte character or an empty segment at the cut, deep
// down and beneath a long name.
func TestDecode_QuotesAPointerAsPathquoteDoes(t *testing.T) {
	t.Parallel()
	deepRaw := strings.Repeat(`{"a":`, 100) + `1` + strings.Repeat(`}`, 100)
	longParent := strings.Repeat("p", 4096)
	for _, tc := range []struct {
		name        string
		fullPointer string
		second      ordered
	}{
		{"exact 64 ASCII runes", "/rows/" + strings.Repeat("a", 58),
			ordered{Rows: map[string]string{strings.Repeat("a", 58): "1"}}},
		{"exact 65 ASCII runes", "/rows/" + strings.Repeat("a", 59),
			ordered{Rows: map[string]string{strings.Repeat("a", 59): "1"}}},
		{"exact 64 runes with tilde escape", "/rows/~0" + strings.Repeat("a", 56),
			ordered{Rows: map[string]string{"~" + strings.Repeat("a", 56): "1"}}},
		{"tilde escape straddling 63-rune cut", "/rows/~0" + strings.Repeat("a", 62),
			ordered{Rows: map[string]string{"~" + strings.Repeat("a", 62): "1"}}},
		{"slash escape straddling 63-rune cut", "/rows/~1" + strings.Repeat("a", 62),
			ordered{Rows: map[string]string{"/" + strings.Repeat("a", 62): "1"}}},
		{"tilde escape just before 63-rune cut", "/rows/~0" + strings.Repeat("a", 63),
			ordered{Rows: map[string]string{"~" + strings.Repeat("a", 63): "1"}}},
		{"tilde escape just inside 63-rune cut", "/rows/~0" + strings.Repeat("a", 61),
			ordered{Rows: map[string]string{"~" + strings.Repeat("a", 61): "1"}}},
		{"exact 64 multi-byte UTF-8 runes", "/rows/" + strings.Repeat("é", 58),
			ordered{Rows: map[string]string{strings.Repeat("é", 58): "1"}}},
		{"exact 65 multi-byte UTF-8 runes", "/rows/" + strings.Repeat("é", 59),
			ordered{Rows: map[string]string{strings.Repeat("é", 59): "1"}}},
		{"empty trailing segment at 64 runes", "/raw/" + strings.Repeat("a", 58) + "/",
			ordered{Raw: jsontext.Value(`{"` + strings.Repeat("a", 58) + `":{"":1}}`)}},
		{"empty trailing segment at 65 runes", "/raw/" + strings.Repeat("a", 59) + "/",
			ordered{Raw: jsontext.Value(`{"` + strings.Repeat("a", 59) + `":{"":1}}`)}},
		{"long single-segment parent key", "/raw/" + longParent + "/leaf",
			ordered{Raw: jsontext.Value(`{"` + longParent + `":{"leaf":1}}`)}},
		{"deep nested path", "/raw" + strings.Repeat("/a", 100),
			ordered{Raw: jsontext.Value(deepRaw)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			report := reportOf(t, ordered{}, tc.second)
			require.Len(t, report, 1)
			wantQuoted := pathquote.Quote(tc.fullPointer)
			assert.True(t, strings.HasPrefix(report[0].Message, wantQuoted+":"),
				"got %q, want prefix %q", report[0].Message, wantQuoted+":")
		})
	}
}

// shapes is a configuration holding a member of each shape whose encoding can
// hold nothing where the member stands, or where one beneath it does.
type shapes struct {
	*PromotedShape

	Flag    bool                  `json:"flag,omitzero"`
	Name    string                `json:"name,omitempty"`
	Quoted  int                   `json:"quoted,string,omitzero"`
	When    time.Time             `json:"when,omitzero"`
	Inner   innerShape            `json:"inner,omitzero"`
	Pointer *innerShape           `json:"pointer,omitzero"`
	Kept    *innerShape           `json:"kept"`
	Rows    map[string]string     `json:"rows,omitempty"`
	Table   map[string]innerShape `json:"table,omitempty"`
	List    []string              `json:"list,omitzero"`
	Raw     jsontext.Value        `json:"raw,omitempty"`
	Any     any                   `json:"any,omitzero"`
	Itself  writesItself          `json:"itself"`
	Extra   map[string]string     `json:",embed"`
}

// innerShape is shapes' struct member, held by value, through a pointer and in
// a map.
type innerShape struct {
	On    bool `json:"on,omitzero"`
	Limit int  `json:"limit,omitzero"`
}

// PromotedShape is embedded in shapes through a pointer, so its member stands
// beside shapes' own, and exported, as json sets no pointer to another.
type PromotedShape struct {
	Label string `json:"label"`
}

// writesItself is a struct whose own MarshalJSON leaves its member out at zero.
type writesItself struct {
	Value int `json:"x"`
}

// MarshalJSON writes no member at zero, though the member's tag leaves nothing
// out.
func (value writesItself) MarshalJSON() ([]byte, error) {
	if value.Value == 0 {
		return []byte(`{}`), nil
	}
	return json.Marshal(map[string]int{"x": value.Value})
}

// moved is one default a row of TestDecode_ReportsWhatEachEncodingHolds moves,
// each side as the report says it.
type moved struct{ pointer, before, after string }

// TestDecode_ReportsWhatEachEncodingHolds holds the report to one finding for
// each place the two encodings differ at, whatever the type there, in either
// direction, a side holding nothing described alike whatever left it out.
func TestDecode_ReportsWhatEachEncodingHolds(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		first, second shapes
		want          []moved
	}{
		{"a bool left out as false", shapes{}, shapes{Flag: true}, []moved{{"/flag", unwritten, `the default "true"`}}},
		{"a string left out as empty", shapes{}, shapes{Name: "n"}, []moved{{"/name", unwritten, `the default "\"n\""`}}},
		{"a number written in a string", shapes{}, shapes{Quoted: 5}, []moved{{"/quoted", unwritten, `the default "\"5\""`}}},
		{"a time left out", shapes{}, shapes{When: time.Unix(0, 0).UTC()},
			[]moved{{"/when", unwritten, `the default "\"1970-01-01T00:00:00Z\""`}}},
		{"a struct left out, each member of the other alone", shapes{}, shapes{Inner: innerShape{On: true, Limit: 3}},
			[]moved{{"/inner/limit", unwritten, `the default "3"`}, {"/inner/on", unwritten, `the default "true"`}}},
		{"a member left out of a struct both hold", shapes{Kept: &innerShape{Limit: 1}}, shapes{Kept: &innerShape{On: true, Limit: 1}},
			[]moved{{"/kept/on", unwritten, `the default "true"`}}},
		{"a pointer to a zero struct", shapes{}, shapes{Pointer: &innerShape{}}, []moved{{"/pointer", unwritten, `the default "{}"`}}},
		{"a pointer to a set struct", shapes{}, shapes{Pointer: &innerShape{On: true}},
			[]moved{{"/pointer/on", unwritten, `the default "true"`}}},
		{"a pointer its encoding writes null", shapes{}, shapes{Kept: &innerShape{On: true}},
			[]moved{{"/kept/on", unwritten, `the default "true"`}}},
		{"a map's entry", shapes{}, shapes{Rows: map[string]string{"a": ""}}, []moved{{"/rows/a", unwritten, `the default "\"\""`}}},
		{"a map's entry at its zero", shapes{}, shapes{Table: map[string]innerShape{"k": {}}},
			[]moved{{"/table/k", unwritten, `the default "{}"`}}},
		{"a list left out and an empty one", shapes{}, shapes{List: []string{}}, []moved{{"/list", unwritten, `the default "[]"`}}},
		{"a list, whole", shapes{List: []string{"a"}}, shapes{List: []string{"a", "b"}},
			[]moved{{"/list", `the default "[\"a\"]"`, `the default "[\"a\",\"b\"]"`}}},
		{"raw JSON, member by member", shapes{Raw: jsontext.Value(`{"b":1,"a":{}}`)}, shapes{Raw: jsontext.Value(`{"c":null,"a":{"x":1},"b":2}`)},
			[]moved{{"/raw/a/x", unwritten, `the default "1"`}, {"/raw/b", `the default "1"`, `the default "2"`},
				{"/raw/c", unwritten, `the default "null"`}}},
		{"raw JSON of another kind", shapes{Raw: jsontext.Value(`{"b":1,"a":2}`)}, shapes{Raw: jsontext.Value(`7`)},
			[]moved{{"/raw", `the default "{\"a\":2,\"b\":1}"`, `the default "7"`}}},
		{"raw JSON alike but for the order written", shapes{Raw: jsontext.Value(`[{"b":1,"a":2}]`)},
			shapes{Raw: jsontext.Value(`[{"a":2,"b":1}]`)}, nil},
		{"an interface of another kind", shapes{Any: map[string]any{"a": true}}, shapes{Any: "a"},
			[]moved{{"/any", `the default "{\"a\":true}"`, `the default "\"a\""`}}},
		{"a type encoding itself", shapes{}, shapes{Itself: writesItself{Value: 1}}, []moved{{"/itself/x", unwritten, `the default "1"`}}},
		{"an embedded struct", shapes{}, shapes{PromotedShape: &PromotedShape{Label: "l"}}, []moved{{"/label", unwritten, `the default "\"l\""`}}},
		{"an embedded struct at its zero", shapes{}, shapes{PromotedShape: &PromotedShape{}}, nil},
		{"an embedded map", shapes{}, shapes{Extra: map[string]string{"k": "v"}}, []moved{{"/k", unwritten, `the default "\"v\""`}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			forward, reverse := make([]ir.Diagnostic, 0, len(tc.want)), make([]ir.Diagnostic, 0, len(tc.want))
			for _, want := range tc.want {
				forward = append(forward, line(want.pointer, want.before, want.after))
				reverse = append(reverse, line(want.pointer, want.after, want.before))
			}
			assert.Empty(t, cmp.Diff(forward, reportOf(t, tc.first, tc.second)), "(-want +got)")
			assert.Empty(t, cmp.Diff(reverse, reportOf(t, tc.second, tc.first)), "(-want +got)")
		})
	}
}

// TestDecode_ReportsAlikeOnEveryRun holds what the report compares and quotes
// whole to one text, though Go ranges over a map in no fixed order: a list
// holding a map, alike at both versions, and an object one version replaces by
// a value of another kind.
func TestDecode_ReportsAlikeOnEveryRun(t *testing.T) {
	t.Parallel()
	object := func() map[string]any { return map[string]any{"a": true, "b": true, "c": true, "d": true} }
	want := []ir.Diagnostic{line("/any", `the default "{\"a\":true,\"b\":true,\"c\":true,\"d\":true}"`, `the default "\"x\""`)}
	for range orderRepeats {
		require.Empty(t, reportOf(t, shapes{Any: []any{object()}}, shapes{Any: []any{object()}}))
		require.Empty(t, cmp.Diff(want, reportOf(t, shapes{Any: object()}, shapes{Any: "x"})), "(-want +got)")
	}
}

// TestDecode_ReportsNoSettingWrittenAtItsZero holds a setting a configuration
// writes at the value its encoding leaves out to no finding, whatever either
// version's default, and the members beside it to theirs.
func TestDecode_ReportsNoSettingWrittenAtItsZero(t *testing.T) {
	t.Parallel()
	schema := options.Schema[shapes]{Versions: []options.Version[shapes]{
		{Defaults: shapes{}},
		{Defaults: shapes{Flag: true, Name: "n", Inner: innerShape{On: true, Limit: 3}, Rows: map[string]string{"a": "A", "b": "B"},
			List: []string{"x"}}},
	}}
	_, _, report, err := options.Decode(schema,
		[]byte(`{"version":1,"flag":false,"name":"","inner":{"on":false},"rows":{"a":""},"list":[]}`), behindCode)
	require.NoError(t, err)
	assert.Equal(t, []string{"/inner/limit", "/rows/b"}, reportedPointers(t, report))
}

// plainMembers is a struct whose members no tag leaves out at their zero, one of
// them raw JSON, whose zero json writes as a null.
type plainMembers struct {
	A   int            `json:"a"`
	B   int            `json:"b"`
	Raw jsontext.Value `json:"raw"`
}

// holdsPlainMembers leaves plainMembers out whole at its zero.
type holdsPlainMembers struct {
	Nested plainMembers `json:"nested,omitzero"`
}

// TestDecode_ReportsNoMemberAtItsZeroOfAStructLeftOut holds a struct one version
// leaves out whole to a finding for the member the other moves alone: one it
// holds at its zero is unmoved, whether or not the configuration writes it.
func TestDecode_ReportsNoMemberAtItsZeroOfAStructLeftOut(t *testing.T) {
	t.Parallel()
	schema := options.Schema[holdsPlainMembers]{Versions: []options.Version[holdsPlainMembers]{
		{}, {Defaults: holdsPlainMembers{Nested: plainMembers{A: 1}}},
	}}
	for _, raw := range []string{`{"version":1}`, `{"version":1,"nested":{"b":0}}`} {
		_, _, report, err := options.Decode(schema, []byte(raw), behindCode)
		require.NoError(t, err)
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/nested/a", unwritten, `the default "1"`)}, report), "%s (-want +got)", raw)
	}
}

// switched is a struct at its zero while it is off, whatever its limit, so an
// encoding leaves out a limit a configuration sets.
type switched struct {
	On    bool `json:"on"`
	Limit int  `json:"limit"`
}

// IsZero reports whether the struct is off.
func (value switched) IsZero() bool { return !value.On }

// pages is a range writing itself as text and reading that text, or an object
// setting either end.
type pages struct{ first, last int }

// MarshalText writes the range about a dash.
func (value pages) MarshalText() ([]byte, error) {
	return fmt.Appendf(nil, "%d-%d", value.first, value.last), nil
}

// UnmarshalJSON reads the text or the object.
func (value *pages) UnmarshalJSON(raw []byte) error {
	if raw[0] == '"' {
		_, err := fmt.Sscanf(string(raw), `"%d-%d"`, &value.first, &value.last)
		return err
	}
	read := struct{ First, Last *int }{&value.first, &value.last}
	return json.Unmarshal(raw, &read)
}

// ownForms is a configuration of types whose encoding is not what a
// configuration writes.
type ownForms struct {
	Switched switched `json:"switched"`
	Pages    pages    `json:"pages"`
}

// TestDecode_ReportsATypeWithACodecOfItsOwnByWhatIsWritten holds a setting the
// configuration writes to no finding where its type's encoding leaves it out or
// writes it in another form, and what the configuration leaves of such a type to
// one.
func TestDecode_ReportsATypeWithACodecOfItsOwnByWhatIsWritten(t *testing.T) {
	t.Parallel()
	schema := options.Schema[ownForms]{Versions: []options.Version[ownForms]{
		{Defaults: ownForms{Pages: pages{first: 0, last: 1}}},
		{Defaults: ownForms{Switched: switched{On: true, Limit: 1}, Pages: pages{first: 0, last: 9}}},
	}}
	switchedOn := line("/switched/on", unwritten, `the default "true"`)
	for _, tc := range []struct {
		name, raw string
		want      []ir.Diagnostic
	}{
		{"nothing", `{"version":1}`, []ir.Diagnostic{
			line("/pages", `the default "\"0-1\""`, `the default "\"0-9\""`),
			line("/switched/limit", unwritten, `the default "1"`), switchedOn,
		}},
		{"a member its type's zero drops", `{"version":1,"switched":{"limit":7},"pages":"0-1"}`, []ir.Diagnostic{switchedOn}},
		{"one end of a range written whole", `{"version":1,"switched":{"on":false,"limit":7},"pages":{"First":2}}`,
			[]ir.Diagnostic{line("/pages", `the default "\"2-1\""`, `the default "\"2-9\""`)}},
		{"both ends of a range", `{"version":1,"switched":{"on":true},"pages":{"First":2,"Last":3}}`,
			[]ir.Diagnostic{line("/switched/limit", unwritten, `the default "1"`)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, _, report, err := options.Decode(schema, []byte(tc.raw), behindCode)
			require.NoError(t, err)
			assert.Empty(t, cmp.Diff(tc.want, report), "(-want +got)")
		})
	}
}

// TestDecode_TellsAZeroApartByWhatHoldsIt holds a nil list and an empty one to a
// finding as a struct's member alone, since both encode alike in a map or a list,
// a pointer to a nil one, which is copied as a nil pointer, being none, and
// two values their type's IsZero calls zero to one anywhere but there, a pointer
// to either as a member among them, since there alone neither is encoded.
func TestDecode_TellsAZeroApartByWhatHoldsIt(t *testing.T) {
	t.Parallel()
	type lists = []string
	type listsByName = map[string]lists
	type switchedByName = map[string]switched
	empty, off, limited := lists{}, switched{}, switched{Limit: 1}
	for name, tc := range map[string]struct{ got, want []ir.Diagnostic }{
		"a list, as a member": {
			reportOf(t, member[lists]{}, member[lists]{F: empty}),
			[]ir.Diagnostic{line("/f", unwritten, `the default "[]"`)},
		},
		"a list, as a member omitempty drops": {
			reportOf(t, randomLeaves{}, randomLeaves{EmptyList: empty}), nil,
		},
		"a list, as an entry of a map": {
			reportOf(t, member[listsByName]{F: listsByName{"a": nil}}, member[listsByName]{F: listsByName{"a": empty}}), nil,
		},
		"a list, as an element of a list": {
			reportOf(t, member[[]lists]{F: []lists{nil}}, member[[]lists]{F: []lists{empty}}), nil,
		},
		"a list, behind a pointer": {
			reportOf(t, member[*lists]{F: new(lists)}, member[*lists]{F: &empty}),
			[]ir.Diagnostic{line("/f", unwritten, `the default "[]"`)},
		},
		"a zero by its type, as a member": {
			reportOf(t, member[switched]{F: off}, member[switched]{F: limited}), nil,
		},
		"a zero by its type, behind a pointer": {
			reportOf(t, member[*switched]{}, member[*switched]{F: &limited}), nil,
		},
		"a zero by its type, alone in a struct": {
			reportOf(t, member[member[switched]]{}, member[member[switched]]{F: member[switched]{F: limited}}),
			[]ir.Diagnostic{line("/f", unwritten, `the default "{}"`)},
		},
		"a zero by its type, as an entry of a map": {
			reportOf(t, member[switchedByName]{F: switchedByName{"a": off}}, member[switchedByName]{F: switchedByName{"a": limited}}),
			[]ir.Diagnostic{line("/f/a/limit", unwritten, `the default "1"`)},
		},
		"a zero by its type, as an element of a list": {
			reportOf(t, member[[]switched]{F: []switched{off}}, member[[]switched]{F: []switched{limited}}),
			[]ir.Diagnostic{line("/f", `the default "[{}]"`, `the default "[{\"limit\":1}]"`)},
		},
	} {
		assert.Empty(t, cmp.Diff(tc.want, tc.got, cmpopts.EquateEmpty()), "%s (-want +got)", name)
	}
}

// TestDecode_QuotesALongDefaultAroundWhatDiffers holds a default too long to
// quote whole to 64 characters of it, an ellipsis at each end cut among them,
// and two that differ to reading apart, wherever they do.
func TestDecode_QuotesALongDefaultAroundWhatDiffers(t *testing.T) {
	t.Parallel()
	long := strings.Repeat
	for _, tc := range []struct {
		name          string
		before, after string
		want          [2]string
	}{
		{"64 characters, whole", `"` + long("v", 62) + `"`, `7`, [2]string{`"` + long("v", 62) + `"`, `7`}},
		{"65 characters", `"` + long("v", 63) + `"`, `7`, [2]string{`"` + long("v", 61) + `…`, `7`}},
		{"differing 32 characters in", long("1", 32) + "2" + long("1", 40), long("1", 32) + "3" + long("1", 40),
			[2]string{long("1", 32) + "2" + long("1", 29) + "…", long("1", 32) + "3" + long("1", 29) + "…"}},
		{"differing 33 characters in", long("1", 33) + "2" + long("1", 40), long("1", 33) + "3" + long("1", 40),
			[2]string{"…" + long("1", 32) + "2" + long("1", 29) + "…", "…" + long("1", 32) + "3" + long("1", 29) + "…"}},
		{"differing at the end", long("1", 99) + "2", long("1", 99) + "3",
			[2]string{"…" + long("1", 32) + "2", "…" + long("1", 32) + "3"}},
		{"one beginning with the other", long("1", 99), long("1", 100),
			[2]string{"…" + long("1", 32), "…" + long("1", 32) + "1"}},
		{"differing within a character", `"` + long("é", 90) + "é" + `"`, `"` + long("é", 90) + "è" + `"`,
			[2]string{"…" + long("é", 31) + `é"`, "…" + long("é", 31) + `è"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			report := reportOf(t, ordered{Raw: jsontext.Value(tc.before)}, ordered{Raw: jsontext.Value(tc.after)})
			want := []ir.Diagnostic{line("/raw", "the default "+strconv.Quote(tc.want[0]), "the default "+strconv.Quote(tc.want[1]))}
			assert.Empty(t, cmp.Diff(want, report), "(-want +got)")
		})
	}
	alone := reportOf(t, ordered{}, ordered{Raw: jsontext.Value(`"` + long("v", 4096) + `"`)})
	want := []ir.Diagnostic{line("/raw", unwritten, "the default "+strconv.Quote(`"`+long("v", 61)+"…"))}
	assert.Empty(t, cmp.Diff(want, alone), "one alone is quoted from its start (-want +got)")
}

// TestReportBetween_RefusesATextThatIsNotJSON holds the report to an error where
// one of its three texts does not read back, never a report with a hole.
func TestReportBetween_RefusesATextThatIsNotJSON(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"written", "before", "after"} {
		texts := map[string]jsontext.Value{"written": []byte(`{}`), "before": []byte(`{"a":1}`), "after": []byte(`{"a":2}`)}
		texts[name] = []byte(`{"a":`)
		report, err := options.ReportBetween(texts["written"], texts["before"], texts["after"], 1, 2, behindCode)
		require.EqualError(t, err, `"/a": invalid JSON after byte 5: unexpected EOF`, name)
		assert.Nil(t, report, name)
	}
}

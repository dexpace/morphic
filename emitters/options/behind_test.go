// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/options"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/pathquote"
)

// reported returns the info finding the upgrade report writes for one moved
// default.
func reported(message string) ir.Diagnostic {
	return ir.NewDiagnostic(ir.SeverityInfo, behindCode, message, ir.Provenance{Source: ir.NoSource})
}

func TestDecode_ReportsEachUnsetSettingWhoseDefaultMoved(t *testing.T) {
	t.Parallel()
	value, stated, report, err := options.Decode(twoVersions(), []byte(`{"version":1}`), behindCode)
	require.NoError(t, err)
	assert.Equal(t, 1, stated)
	assert.Empty(t, cmp.Diff(firstSettings(), value), "the report moves no default into the value")
	want := []ir.Diagnostic{
		reported(`"/name": the default "\"first\"" at options version 1, the one stated, ` +
			`and the default "\"second\"" at version 2, the current one`),
		reported(`"/raw/b": the default "0" at options version 1, the one stated, ` +
			`and the default "2" at version 2, the current one`),
		reported(`"/rows/b": no default at options version 1, the one stated, ` +
			`and the default "\"2\"" at version 2, the current one`),
	}
	assert.Empty(t, cmp.Diff(want, report))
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
	want := []string{"/raw", "/raw/x/y", "/rows/a", "/rows/a~1b", "/rows/a0", "/rows/a~0"}

	var first []ir.Diagnostic
	for range 16 {
		_, _, report, err := options.Decode(schema, []byte(`{"version":1}`), behindCode)
		require.NoError(t, err)
		assert.Equal(t, want, reportedPointers(t, report), "a pointer before any it is a prefix of")
		if first == nil {
			first = report
			continue
		}
		assert.Empty(t, cmp.Diff(first, report), "the report reads alike on every run")
	}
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

func TestDecode_RefusesAReportItCannotEncode(t *testing.T) {
	t.Parallel()
	schema := options.Schema[member[fragile]]{Versions: []options.Version[member[fragile]]{
		{Defaults: member[fragile]{F: "one"}},
		{Defaults: member[fragile]{F: "two"}},
	}}
	got, stated, report, err := options.Decode(schema, []byte(`{"version":1,"f":"refused"}`), behindCode)
	require.ErrorIs(t, err, errFragile, "never a report with a hole")
	assert.ErrorContains(t, err, "upgrade report from options version 1")
	assert.Zero(t, stated)
	assert.Empty(t, report)
	assert.Empty(t, cmp.Diff(member[fragile]{}, got))

	got, _, _, err = options.Decode(schema, []byte(`{"version":2,"f":"refused"}`), behindCode)
	require.NoError(t, err, "at the last version no report is encoded")
	assert.Equal(t, fragile("refused"), got.F)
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
		reported(`"/raw/a/b/f": no default at options version 1, the one stated, ` +
			`and the default "5" at version 2, the current one`),
	}
	assert.Empty(t, cmp.Diff(want, report))
}

func TestDecode_QuotesWhatItReportsBounded(t *testing.T) {
	t.Parallel()
	long := func(character string) string { return strings.Repeat(character, 4096) }
	schema := options.Schema[ordered]{Versions: []options.Version[ordered]{
		{Defaults: ordered{}},
		{Defaults: ordered{Rows: map[string]string{long("k"): long("v")}}},
	}}
	_, _, report, err := options.Decode(schema, []byte(`{"version":1}`), behindCode)
	require.NoError(t, err)
	require.Len(t, report, 1)
	message := report[0].Message
	pointer := pathquote.Quote("/rows/" + long("k"))
	assert.True(t, strings.HasPrefix(message, pointer+":"), "the pointer is cut by its tail: %.80s", message)
	assert.Contains(t, message, strconv.Quote(`"`+long("v")[:63]), "the value is cut")
	assert.NotContains(t, message, strings.Repeat("k", 65))
	assert.NotContains(t, message, strings.Repeat("v", 64))

	for raw, want := range map[string]error{
		`{"version":"` + long("x") + `"}`: options.ErrNoVersion,
		`{"version":` + long("9") + `}`:   options.ErrNewerVersion,
	} {
		_, _, _, err := options.Decode(twoVersions(), []byte(raw), behindCode)
		require.ErrorIs(t, err, want)
		assert.NotContains(t, err.Error(), strings.Repeat("x", 65))
		assert.NotContains(t, err.Error(), strings.Repeat("9", 65))
		assert.Less(t, len(err.Error()), 256, "the version is quoted at most 64 characters long")
	}
}

// omitted is a configuration each of whose members its encoding leaves out
// at its zero: a bool and a struct under omitzero, a string under
// omitempty, a map and a pointer, so a default moving from or to its zero
// is reported by the zero it holds, and a map's entry or what a pointer
// points to by its absence.
type omitted struct {
	Flag    bool                    `json:"flag,omitzero"`
	Name    string                  `json:"name,omitempty"`
	Inner   omittedInner            `json:"inner,omitzero"`
	Guarded *omittedInner           `json:"guarded,omitzero"`
	Rows    map[string]string       `json:"rows,omitempty"`
	Table   map[string]omittedInner `json:"table,omitempty"`
	Page    *int                    `json:"page,omitzero"`
}

// omittedInner is omitted's struct member, holding one bool under omitzero.
type omittedInner struct {
	On bool `json:"on,omitzero"`
}

func TestDecode_ReportsTheZeroAnEncodingLeavesOut(t *testing.T) {
	t.Parallel()
	page := 2
	zero, set := omitted{}, omitted{
		Flag: true, Name: "n", Inner: omittedInner{On: true}, Guarded: &omittedInner{On: true},
		Rows: map[string]string{"a": "A"}, Table: map[string]omittedInner{"k": {On: true}}, Page: &page,
	}
	line := func(pointer, before, after string) ir.Diagnostic {
		return reported(strconv.Quote(pointer) + ": " + before + " at options version 1, the one stated, and " +
			after + " at version 2, the current one")
	}
	for _, tc := range []struct {
		name          string
		first, second omitted
		want          []ir.Diagnostic
	}{
		{"from the zero", zero, set, []ir.Diagnostic{
			line("/flag", `the default "false"`, `the default "true"`),
			line("/guarded/on", "no default", `the default "true"`),
			line("/inner/on", `the default "false"`, `the default "true"`),
			line("/name", `the default "\"\""`, `the default "\"n\""`),
			line("/page", "no default", `the default "2"`),
			line("/rows/a", "no default", `the default "\"A\""`),
			line("/table/k/on", "no default", `the default "true"`),
		}},
		{"to the zero", set, zero, []ir.Diagnostic{
			line("/flag", `the default "true"`, `the default "false"`),
			line("/guarded/on", `the default "true"`, "no default"),
			line("/inner/on", `the default "true"`, `the default "false"`),
			line("/name", `the default "\"n\""`, `the default "\"\""`),
			line("/page", `the default "2"`, "no default"),
			line("/rows/a", `the default "\"A\""`, "no default"),
			line("/table/k/on", `the default "true"`, "no default"),
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			schema := options.Schema[omitted]{Versions: []options.Version[omitted]{
				{Defaults: tc.first}, {Defaults: tc.second},
			}}
			_, _, report, err := options.Decode(schema, []byte(`{"version":1}`), behindCode)
			require.NoError(t, err)
			assert.Empty(t, cmp.Diff(tc.want, report))
		})
	}
}

// behindPointer holds omittedInner through a pointer, which both versions
// set, so the struct it points to leaves out its zero member.
type behindPointer struct {
	Inner *omittedInner `json:"inner"`
}

func TestDecode_ReportsTheZeroAStructBehindAPointerLeavesOut(t *testing.T) {
	t.Parallel()
	schema := options.Schema[behindPointer]{Versions: []options.Version[behindPointer]{
		{Defaults: behindPointer{Inner: &omittedInner{}}},
		{Defaults: behindPointer{Inner: &omittedInner{On: true}}},
	}}
	_, _, report, err := options.Decode(schema, []byte(`{"version":1}`), behindCode)
	require.NoError(t, err)
	assert.Empty(t, cmp.Diff([]ir.Diagnostic{reported(`"/inner/on": the default "false" at options version 1, ` +
		`the one stated, and the default "true" at version 2, the current one`)}, report))
}

// refusesZero encodes as its text unless that text is empty, its zero, which
// omitzero leaves out of every encoding but the report's own.
type refusesZero string

// errRefusesZero is what refusesZero's encoder refuses with.
var errRefusesZero = errors.New("refusesZero refuses to encode its zero")

// MarshalJSON writes refusesZero's text, refusing the empty text.
func (value refusesZero) MarshalJSON() ([]byte, error) {
	if value == "" {
		return nil, errRefusesZero
	}
	return json.Marshal(string(value))
}

// zeroRefused holds a refusesZero its encoding leaves out at its zero.
type zeroRefused struct {
	Label refusesZero `json:"label,omitzero"`
}

func TestDecode_RefusesAReportWhoseZeroDoesNotEncode(t *testing.T) {
	t.Parallel()
	schema := options.Schema[zeroRefused]{Versions: []options.Version[zeroRefused]{
		{Defaults: zeroRefused{}},
		{Defaults: zeroRefused{Label: "set"}},
	}}
	_, stated, report, err := options.Decode(schema, []byte(`{"version":1}`), behindCode)
	require.ErrorIs(t, err, errRefusesZero, "never a report with a hole")
	assert.ErrorContains(t, err, "upgrade report from options version 1")
	assert.Zero(t, stated)
	assert.Empty(t, report)
}

// selfWritten is a struct that encodes itself, leaving out its member at its
// zero, so the encoder names no type for what it writes.
type selfWritten struct {
	X int `json:"x"`
}

// MarshalJSON writes selfWritten's member, leaving it out at its zero.
func (value selfWritten) MarshalJSON() ([]byte, error) {
	if value.X == 0 {
		return []byte(`{}`), nil
	}
	return json.Marshal(map[string]int{"x": value.X})
}

// holdsSelfWritten holds a selfWritten member.
type holdsSelfWritten struct {
	Inner selfWritten `json:"inner"`
}

func TestDecode_ReportsNoDefaultWhereAStructWritingItselfLeavesAMemberOut(t *testing.T) {
	t.Parallel()
	schema := options.Schema[holdsSelfWritten]{Versions: []options.Version[holdsSelfWritten]{
		{Defaults: holdsSelfWritten{}},
		{Defaults: holdsSelfWritten{Inner: selfWritten{X: 1}}},
	}}
	_, _, report, err := options.Decode(schema, []byte(`{"version":1}`), behindCode)
	require.NoError(t, err)
	assert.Empty(t, cmp.Diff([]ir.Diagnostic{reported(`"/inner/x": no default at options version 1, ` +
		`the one stated, and the default "1" at version 2, the current one`)}, report),
		"what a struct writing itself leaves out is its own to say")
}

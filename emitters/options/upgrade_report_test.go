// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options_test

import (
	"encoding"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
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
	assert.Empty(t, cmp.Diff(firstSettings(), value), "the report moves no default into the value (-want +got)")
	want := []ir.Diagnostic{
		reported(`"/name": the default "\"first\"" at options version 1, the one stated, ` +
			`and the default "\"second\"" at version 2, the current one`),
		reported(`"/raw/b": the default "0" at options version 1, the one stated, ` +
			`and the default "2" at version 2, the current one`),
		reported(`"/rows/b": no default at options version 1, the one stated, ` +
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
	for range 16 {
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
	assert.Empty(t, cmp.Diff(member[fragile]{}, got), "(-want +got)")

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
	assert.Empty(t, cmp.Diff(want, report), "(-want +got)")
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
		`{"version":"` + long("x") + `"}`: options.ErrInvalidVersion,
		`{"version":` + long("9") + `}`:   options.ErrNewerVersion,
	} {
		_, _, _, decodeErr := options.Decode(twoVersions(), []byte(raw), behindCode)
		require.ErrorIs(t, decodeErr, want)
		assert.NotContains(t, decodeErr.Error(), strings.Repeat("x", 65))
		assert.NotContains(t, decodeErr.Error(), strings.Repeat("9", 65))
		assert.Less(t, len(decodeErr.Error()), 256, "the version is quoted at most 64 characters long")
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
			assert.Empty(t, cmp.Diff(tc.want, reportOf(t, tc.first, tc.second)), "(-want +got)")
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
		`the one stated, and the default "true" at version 2, the current one`)}, report), "(-want +got)")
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
	Value int `json:"x"`
}

// MarshalJSON writes selfWritten's member, leaving it out at its zero.
func (value selfWritten) MarshalJSON() ([]byte, error) {
	if value.Value == 0 {
		return []byte(`{}`), nil
	}
	return json.Marshal(map[string]int{"x": value.Value})
}

// holdsSelfWritten holds a selfWritten member.
type holdsSelfWritten struct {
	Inner selfWritten `json:"inner"`
}

func TestDecode_ReportsNoDefaultWhereAStructWritingItselfLeavesAMemberOut(t *testing.T) {
	t.Parallel()
	schema := options.Schema[holdsSelfWritten]{Versions: []options.Version[holdsSelfWritten]{
		{Defaults: holdsSelfWritten{}},
		{Defaults: holdsSelfWritten{Inner: selfWritten{Value: 1}}},
	}}
	_, _, report, err := options.Decode(schema, []byte(`{"version":1}`), behindCode)
	require.NoError(t, err)
	assert.Empty(t, cmp.Diff([]ir.Diagnostic{reported(`"/inner/x": no default at options version 1, ` +
		`the one stated, and the default "1" at version 2, the current one`)}, report),
		"what a struct writing itself leaves out is its own to say (-want +got)")
}

// line is the finding reporting one default as before under version 1 and
// after under version 2.
func line(pointer, before, after string) ir.Diagnostic {
	return reported(strconv.Quote(pointer) + ": " + before + " at options version 1, the one stated, and " +
		after + " at version 2, the current one")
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

// changesKind is a configuration of members whose default can move between an
// object and a value of another kind, or to or from an object with no member.
type changesKind struct {
	Raw     jsontext.Value               `json:"raw,omitempty"`
	Any     any                          `json:"any,omitzero"`
	Kept    *omittedInner                `json:"kept"`
	Omitted *omittedInner                `json:"omitted,omitzero"`
	Entries map[string]omittedInner      `json:"entries,omitempty"`
	Tables  map[string]map[string]string `json:"tables,omitempty"`
	Inner   nullAtZero                   `json:"inner"`
}

// nullAtZero is a struct that encodes itself, as null at its zero.
type nullAtZero struct {
	Value int
	Set   bool
}

// MarshalJSONTo writes null at the zero and an object otherwise.
func (value *nullAtZero) MarshalJSONTo(encoder *jsontext.Encoder) error {
	if !value.Set {
		return encoder.WriteToken(jsontext.Null)
	}
	return encoder.WriteValue(fmt.Appendf(nil, `{"x":%d}`, value.Value))
}

// UnmarshalJSONFrom reads what MarshalJSONTo writes.
func (value *nullAtZero) UnmarshalJSONFrom(decoder *jsontext.Decoder) error {
	var read *struct {
		Value int `json:"x"`
	}
	if err := json.UnmarshalDecode(decoder, &read); err != nil || read == nil {
		return err
	}
	value.Set, value.Value = true, read.Value
	return nil
}

// TestDecode_ReportsADefaultThatChangesKindOnce holds a default that is an
// object at one version and a value of another kind, or nothing, at the other
// to one finding naming both values whole, in either direction, and an object
// with no member, a map's entry among them, to being a default like any other.
func TestDecode_ReportsADefaultThatChangesKindOnce(t *testing.T) {
	t.Parallel()
	const none = "no default"
	for _, tc := range []struct {
		name          string
		first, second changesKind
		pointer       string
		before, after string
	}{
		{"an object and a number in raw JSON", changesKind{Raw: jsontext.Value(`{"a":1}`)}, changesKind{Raw: jsontext.Value(`7`)},
			"/raw", `the default "{\"a\":1}"`, `the default "7"`},
		{"an object and a string in an any", changesKind{Any: map[string]any{"a": true}}, changesKind{Any: "a"},
			"/any", `the default "{\"a\":true}"`, `the default "\"a\""`},
		{"a nil pointer written null and one to a zero struct", changesKind{}, changesKind{Kept: &omittedInner{}},
			"/kept", `the default "null"`, `the default "{}"`},
		{"a nil pointer left out and one to a zero struct", changesKind{}, changesKind{Omitted: &omittedInner{}},
			"/omitted", none, `the default "{}"`},
		{"a map's entry at its zero", changesKind{}, changesKind{Entries: map[string]omittedInner{"k": {}}},
			"/entries/k", none, `the default "{}"`},
		{"an empty map in a map", changesKind{}, changesKind{Tables: map[string]map[string]string{"k": {}}},
			"/tables/k", none, `the default "{}"`},
		{"a nil interface left out and a string", changesKind{}, changesKind{Any: "a"},
			"/any", none, `the default "\"a\""`},
		{"a struct writing itself null at its zero", changesKind{}, changesKind{Inner: nullAtZero{Set: true}},
			"/inner", `the default "null"`, `the default "{\"x\":0}"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, cmp.Diff([]ir.Diagnostic{line(tc.pointer, tc.before, tc.after)}, reportOf(t, tc.first, tc.second)), "(-want +got)")
			assert.Empty(t, cmp.Diff([]ir.Diagnostic{line(tc.pointer, tc.after, tc.before)}, reportOf(t, tc.second, tc.first)), "(-want +got)")
		})
	}
}

// besideAnOmitted is a configuration whose members under omitempty are
// followed by one of a name as long, whose value begins where theirs did
// before the encoder saw them empty and took them back.
type besideAnOmitted struct {
	Prefix string         `json:"prefix,omitempty"`
	Limits int            `json:"limits,omitzero"`
	Labels *omittedInner  `json:"labels,omitempty"`
	Resend resend         `json:"resend"`
	Caches *resend        `json:"caches,omitempty"`
	Tables map[string]int `json:"tables"`
	Anyone any            `json:"anyone,omitempty"`
	Others string         `json:"others,omitzero"`
}

// resend holds one number left out at its zero.
type resend struct {
	Limit int `json:"limit,omitzero"`
}

// TestDecode_ReportsAMembersOwnTypeAfterOneTakenBack holds the zero the report
// names to the member's own type where the encoder wrote the member before it,
// found it empty and took it back, a pointer's and an interface's among them,
// and to the same words where the member before it holds a value.
func TestDecode_ReportsAMembersOwnTypeAfterOneTakenBack(t *testing.T) {
	t.Parallel()
	base := func(change func(changed *besideAnOmitted)) besideAnOmitted {
		changed := besideAnOmitted{Tables: map[string]int{}}
		change(&changed)
		return changed
	}
	for _, tc := range []struct {
		name          string
		first, second besideAnOmitted
		want          ir.Diagnostic
	}{
		{"after an empty string", base(func(*besideAnOmitted) {}), base(func(changed *besideAnOmitted) { changed.Limits = 3 }),
			line("/limits", `the default "0"`, `the default "3"`)},
		{"after a pointer to an empty struct", base(func(changed *besideAnOmitted) { changed.Labels = &omittedInner{} }),
			base(func(changed *besideAnOmitted) { changed.Labels, changed.Resend.Limit = &omittedInner{}, 3 }),
			line("/resend/limit", `the default "0"`, `the default "3"`)},
		{"after an interface holding an empty string", base(func(changed *besideAnOmitted) { changed.Anyone = "" }),
			base(func(changed *besideAnOmitted) { changed.Anyone, changed.Others = "", "o" }),
			line("/others", `the default "\"\""`, `the default "\"o\""`)},
		{"after a nil pointer to a struct", base(func(changed *besideAnOmitted) { changed.Tables["a"] = 1 }), base(func(*besideAnOmitted) {}),
			line("/tables/a", `the default "1"`, "no default")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, cmp.Diff([]ir.Diagnostic{tc.want}, reportOf(t, tc.first, tc.second)), "(-want +got)")
			tc.first.Prefix, tc.second.Prefix = "p", "p"
			tc.first.Caches, tc.second.Caches = &resend{Limit: 1}, &resend{Limit: 1}
			assert.Empty(t, cmp.Diff([]ir.Diagnostic{tc.want}, reportOf(t, tc.first, tc.second)), "beside members holding a value (-want +got)")
		})
	}
}

// rawAfterAnOmitted is a configuration whose raw member follows one of a name
// as long, and holds members of the names that one's empty structs hold.
type rawAfterAnOmitted struct {
	Shaped *shaped        `json:"shaped,omitempty"`
	Source jsontext.Value `json:"source,omitempty"`
}

// shaped and heldName are structs whose encoding is empty where the string
// innermost is.
type shaped struct {
	Held *heldName `json:"held,omitempty"`
}

type heldName struct {
	Name string `json:"name,omitempty"`
}

// TestDecode_ReportsNoTypeOfWhatAMemberTakenBackHeld holds what raw JSON leaves
// out to being no default, though the structs the encoder wrote and took back
// before it held a member of each name at the same place.
func TestDecode_ReportsNoTypeOfWhatAMemberTakenBackHeld(t *testing.T) {
	t.Parallel()
	schema := options.Schema[rawAfterAnOmitted]{Versions: []options.Version[rawAfterAnOmitted]{
		{Defaults: rawAfterAnOmitted{Source: jsontext.Value(`{"held":{}}`)}},
		{Defaults: rawAfterAnOmitted{Source: jsontext.Value(`{"held":{"name":"x"}}`)}},
	}}
	_, _, report, err := options.Decode(schema, []byte(`{"version":1,"shaped":{"held":{}}}`), behindCode)
	require.NoError(t, err)
	assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/source/held/name", "no default", `the default "\"x\""`)}, report), "(-want +got)")
}

// listed is a configuration whose list is left out only where it is nil.
type listed struct {
	Items []string `json:"items,omitzero"`
}

// TestDecode_ReportsNoDefaultThatEncodesAlike holds a list that is nil at one
// version, and so left out, and empty at the other to no finding: both are the
// empty list a configuration reads.
func TestDecode_ReportsNoDefaultThatEncodesAlike(t *testing.T) {
	t.Parallel()
	assert.Empty(t, reportOf(t, listed{}, listed{Items: []string{}}))
	assert.Empty(t, reportOf(t, listed{Items: []string{}}, listed{}))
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

// reportBetweenValues returns the upgrade report comparing first and second
// directly through Encode and ReportBetween, without copyThroughJSON turning
// interface-held structs into maps or dropping empty embedded pointers.
func reportBetweenValues(t *testing.T, first, second any) []ir.Diagnostic {
	t.Helper()
	before, err := options.Encode(first)
	require.NoError(t, err)
	after, err := options.Encode(second)
	require.NoError(t, err)
	report, err := options.ReportBetween(before, after, 1, 2, behindCode)
	require.NoError(t, err)
	return report
}

// heldInAny holds a dynamic value under an interface member.
type heldInAny struct {
	Any any `json:"any,omitzero"`
}

// innerFlag holds a single boolean omitted at its zero.
type innerFlag struct {
	Flag bool `json:"flag,omitzero"`
}

// firstShape and secondShape are distinct struct types stored in one interface.
type firstShape struct {
	Name string `json:"name"`
}

type secondShape struct {
	Name  string `json:"name"`
	Extra string `json:"extra,omitempty"`
}

// numericChoice and textChoice share a JSON member name with different Go types.
type numericChoice struct {
	Value int `json:"value,omitzero"`
}

type textChoice struct {
	Value string `json:"value,omitempty"`
}

// TestDecode_ReportsOmittedFieldsOfAStructHeldInAnInterface holds an interface
// member to its concrete struct's own fields: an omitted field of the held
// struct reports its zero, a field the held struct lacks reports no default,
// and a nil interface reports no default.
func TestDecode_ReportsOmittedFieldsOfAStructHeldInAnInterface(t *testing.T) {
	t.Parallel()
	const none = "no default"
	for _, tc := range []struct {
		name          string
		first, second heldInAny
		pointer       string
		before, after string
	}{
		{"struct value omitting a bool", heldInAny{Any: innerFlag{}}, heldInAny{Any: innerFlag{Flag: true}},
			"/any/flag", `the default "false"`, `the default "true"`},
		{"struct pointer omitting a bool", heldInAny{Any: &innerFlag{}}, heldInAny{Any: &innerFlag{Flag: true}},
			"/any/flag", `the default "false"`, `the default "true"`},
		{"two different struct types", heldInAny{Any: firstShape{Name: "a"}}, heldInAny{Any: secondShape{Name: "a", Extra: "b"}},
			"/any/extra", none, `the default "\"b\""`},
		{"nil interface beside a struct", heldInAny{}, heldInAny{Any: innerFlag{Flag: true}},
			"/any/flag", none, `the default "true"`},
		{"same member name with different Go types", heldInAny{Any: numericChoice{}}, heldInAny{Any: textChoice{Value: "v"}},
			"/any/value", `the default "0"`, `the default "\"v\""`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, cmp.Diff([]ir.Diagnostic{line(tc.pointer, tc.before, tc.after)},
				reportBetweenValues(t, tc.first, tc.second)), "(-want +got)")
			assert.Empty(t, cmp.Diff([]ir.Diagnostic{line(tc.pointer, tc.after, tc.before)},
				reportBetweenValues(t, tc.second, tc.first)), "(-want +got)")
		})
	}
}

// NamedMember is an embedded struct whose member is always written.
type NamedMember struct {
	Name string `json:"name"`
}

// OmittedNamedMember is an embedded struct whose members are omitted when empty.
type OmittedNamedMember struct {
	Keep string `json:"keep,omitempty"`
	Name string `json:"name,omitempty"`
}

type anonymousPointer struct {
	*NamedMember
}

type anonymousOmittedPointer struct {
	*OmittedNamedMember
}

type anonymousValue struct {
	OmittedNamedMember
}

type explicitEmbeddedValue struct {
	Member OmittedNamedMember `json:",embed"`
}

type explicitEmbeddedPointer struct {
	Member *NamedMember `json:",embed"`
}

type explicitEmbeddedOmittedPointer struct {
	Member *OmittedNamedMember `json:",embed"`
}

type omittedOuterWithEmbedded struct {
	Pointer anonymousPointer `json:"pointer,omitzero"`
	Value   anonymousValue   `json:"value,omitzero"`
}

type recursiveEmbedded struct {
	*recursiveEmbedded

	Name string `json:"name,omitempty"`
}

type cycleAlpha struct {
	*cycleBeta

	Name string `json:"name,omitempty"`
}

type cycleBeta struct {
	*cycleAlpha

	Label string `json:"label,omitempty"`
}

type mapOfEmbeddedPointer struct {
	Entries map[string]anonymousOmittedPointer `json:",embed"`
}

type ignoredAndUntagged struct {
	Ignored string `json:"-"`
	Default string
	secret  string
}

type holdsUntagged struct {
	Outer ignoredAndUntagged `json:"outer,omitzero"`
}

type omittedNullAtZero struct {
	Inner nullAtZero `json:"inner,omitzero"`
}

// TestDecode_ReportsEmbeddedStructDefaultsByPresence holds embedded structs and
// embedded pointers (both anonymous and explicit ",embed") to reporting zero
// defaults only when the embedded struct is present, never when an embedded
// pointer is nil, and guards recursive embedded pointers and custom marshalers.
func TestDecode_ReportsEmbeddedStructDefaultsByPresence(t *testing.T) {
	t.Parallel()
	const none = "no default"
	t.Run("anonymous pointer nil vs empty string", func(t *testing.T) {
		t.Parallel()
		first, second := anonymousPointer{}, anonymousPointer{NamedMember: &NamedMember{Name: ""}}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/name", none, `the default "\"\""`)}, reportOf(t, first, second)), "(-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/name", `the default "\"\""`, none)}, reportOf(t, second, first)), "(-want +got)")
	})
	t.Run("anonymous pointer nil vs set string", func(t *testing.T) {
		t.Parallel()
		first, second := anonymousPointer{}, anonymousPointer{NamedMember: &NamedMember{Name: "x"}}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/name", none, `the default "\"x\""`)}, reportOf(t, first, second)), "(-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/name", `the default "\"x\""`, none)}, reportOf(t, second, first)), "(-want +got)")
	})
	t.Run("anonymous pointer non-nil with omitempty", func(t *testing.T) {
		t.Parallel()
		first := anonymousOmittedPointer{OmittedNamedMember: &OmittedNamedMember{Name: ""}}
		second := anonymousOmittedPointer{OmittedNamedMember: &OmittedNamedMember{Name: "x"}}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/name", `the default "\"\""`, `the default "\"x\""`)},
			reportBetweenValues(t, first, second)), "(-want +got)")
		keptFirst := anonymousOmittedPointer{OmittedNamedMember: &OmittedNamedMember{Keep: "k"}}
		keptSecond := anonymousOmittedPointer{OmittedNamedMember: &OmittedNamedMember{Keep: "k", Name: "x"}}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/name", `the default "\"\""`, `the default "\"x\""`)},
			reportOf(t, keptFirst, keptSecond)), "(-want +got)")
	})
	t.Run("value-embedded struct", func(t *testing.T) {
		t.Parallel()
		first, second := anonymousValue{}, anonymousValue{OmittedNamedMember{Name: "x"}}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/name", `the default "\"\""`, `the default "\"x\""`)},
			reportOf(t, first, second)), "(-want +got)")
	})
	t.Run("omitted outer struct with value and pointer embeds", func(t *testing.T) {
		t.Parallel()
		second := omittedOuterWithEmbedded{
			Value:   anonymousValue{OmittedNamedMember{Name: "x"}},
			Pointer: anonymousPointer{NamedMember: &NamedMember{Name: "y"}},
		}
		want := []ir.Diagnostic{
			line("/pointer/name", none, `the default "\"y\""`),
			line("/value/name", `the default "\"\""`, `the default "\"x\""`),
		}
		assert.Empty(t, cmp.Diff(want, reportOf(t, omittedOuterWithEmbedded{}, second)), "(-want +got)")
	})
	t.Run("explicit embed value and pointer", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/name", `the default "\"\""`, `the default "\"x\""`)},
			reportOf(t, explicitEmbeddedValue{}, explicitEmbeddedValue{Member: OmittedNamedMember{Name: "x"}})), "(-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/name", none, `the default "\"\""`)},
			reportOf(t, explicitEmbeddedPointer{}, explicitEmbeddedPointer{Member: &NamedMember{Name: ""}})), "(-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/name", none, `the default "\"x\""`)},
			reportOf(t, explicitEmbeddedPointer{}, explicitEmbeddedPointer{Member: &NamedMember{Name: "x"}})), "(-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/name", `the default "\"\""`, `the default "\"x\""`)},
			reportBetweenValues(t, explicitEmbeddedOmittedPointer{Member: &OmittedNamedMember{}},
				explicitEmbeddedOmittedPointer{Member: &OmittedNamedMember{Name: "x"}})), "(-want +got)")
	})
	t.Run("recursive embedded pointers", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/name", `the default "\"\""`, `the default "\"x\""`)},
			reportBetweenValues(t, recursiveEmbedded{recursiveEmbedded: &recursiveEmbedded{}},
				recursiveEmbedded{Name: "x"})), "(-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/label", `the default "\"\""`, `the default "\"x\""`)},
			reportBetweenValues(t, cycleAlpha{cycleBeta: &cycleBeta{cycleAlpha: &cycleAlpha{}}},
				cycleAlpha{cycleBeta: &cycleBeta{Label: "x"}})), "(-want +got)")
	})
	t.Run("embedded map entries keep independent struct snapshots", func(t *testing.T) {
		t.Parallel()
		first := mapOfEmbeddedPointer{Entries: map[string]anonymousOmittedPointer{
			"a": {OmittedNamedMember: &OmittedNamedMember{}},
			"b": {},
		}}
		second := mapOfEmbeddedPointer{Entries: map[string]anonymousOmittedPointer{
			"a": {OmittedNamedMember: &OmittedNamedMember{Name: "x"}},
			"b": {OmittedNamedMember: &OmittedNamedMember{Name: "y"}},
		}}
		want := []ir.Diagnostic{
			line("/a/name", `the default "\"\""`, `the default "\"x\""`),
			line("/b/name", none, `the default "\"y\""`),
		}
		assert.Empty(t, cmp.Diff(want, reportBetweenValues(t, first, second)), "(-want +got)")
	})
	t.Run("ignored unexported and untagged fields", func(t *testing.T) {
		t.Parallel()
		second := holdsUntagged{Outer: ignoredAndUntagged{Ignored: "skip", Default: "d", secret: "private"}}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/outer/Default", `the default "\"\""`, `the default "\"d\""`)},
			reportOf(t, holdsUntagged{}, second)), "(-want +got)")
	})
	t.Run("omitted custom marshaler struct", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/inner/x", none, `the default "1"`)},
			reportOf(t, omittedNullAtZero{}, omittedNullAtZero{Inner: nullAtZero{Set: true, Value: 1}})), "(-want +got)")
	})
}

type embeddedFallbackMap struct {
	Extra map[string]string `json:",embed"`
	Known string            `json:"known,omitempty"`
}

type embeddedFallbackRaw struct {
	Known string         `json:"known,omitempty"`
	Extra jsontext.Value `json:",embed"`
}

// TestDecode_ReportsEmbeddedFallbackMembersAsNoDefault holds absent members of
// an embedded map or jsontext.Value fallback to reporting no default, even when
// the added value is the empty string, while explicit struct fields beside the
// fallback still report their zero.
func TestDecode_ReportsEmbeddedFallbackMembersAsNoDefault(t *testing.T) {
	t.Parallel()
	const none = "no default"
	for _, tc := range []struct {
		name          string
		first, second embeddedFallbackMap
		want          []ir.Diagnostic
	}{
		{"map fallback empty string", embeddedFallbackMap{}, embeddedFallbackMap{Extra: map[string]string{"k": ""}},
			[]ir.Diagnostic{line("/k", none, `the default "\"\""`)}},
		{"map fallback non-empty string", embeddedFallbackMap{}, embeddedFallbackMap{Extra: map[string]string{"k": "v"}},
			[]ir.Diagnostic{line("/k", none, `the default "\"v\""`)}},
		{"map fallback beside explicit field", embeddedFallbackMap{},
			embeddedFallbackMap{Known: "a", Extra: map[string]string{"k": "v"}},
			[]ir.Diagnostic{
				line("/k", none, `the default "\"v\""`),
				line("/known", `the default "\"\""`, `the default "\"a\""`),
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, cmp.Diff(tc.want, reportOf(t, tc.first, tc.second)), "(-want +got)")
		})
	}
	for _, tc := range []struct {
		name          string
		first, second embeddedFallbackRaw
		want          []ir.Diagnostic
	}{
		{"raw fallback empty string", embeddedFallbackRaw{}, embeddedFallbackRaw{Extra: jsontext.Value(`{"k":""}`)},
			[]ir.Diagnostic{line("/k", none, `the default "\"\""`)}},
		{"raw fallback non-empty string", embeddedFallbackRaw{}, embeddedFallbackRaw{Extra: jsontext.Value(`{"k":"v"}`)},
			[]ir.Diagnostic{line("/k", none, `the default "\"v\""`)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, cmp.Diff(tc.want, reportOf(t, tc.first, tc.second)), "(-want +got)")
		})
	}
}

// rawBeforeStruct places a jsontext.Value member before a struct member so
// nested objects inside Raw sit at offsets earlier than Inner's recorded entry.
type rawBeforeStruct struct {
	Raw   jsontext.Value `json:"raw"`
	Inner omittedInner   `json:"inner"`
}

// TestDecode_ReportsNoDefaultInsideRawJSONBeforeAStruct holds a nested object
// inside a jsontext.Value preceding a struct field to carrying no Go type,
// rather than inheriting the later struct's recorded type.
func TestDecode_ReportsNoDefaultInsideRawJSONBeforeAStruct(t *testing.T) {
	t.Parallel()
	first := rawBeforeStruct{Raw: jsontext.Value(`{"a":{}}`)}
	second := rawBeforeStruct{Raw: jsontext.Value(`{"a":{"on":true}}`), Inner: omittedInner{On: true}}
	wantForward := []ir.Diagnostic{
		line("/inner/on", `the default "false"`, `the default "true"`),
		line("/raw/a/on", "no default", `the default "true"`),
	}
	wantReverse := []ir.Diagnostic{
		line("/inner/on", `the default "true"`, `the default "false"`),
		line("/raw/a/on", `the default "true"`, "no default"),
	}
	assert.Empty(t, cmp.Diff(wantForward, reportOf(t, first, second)), "(-want +got)")
	assert.Empty(t, cmp.Diff(wantReverse, reportOf(t, second, first)), "(-want +got)")
}

// TestDecode_PointerTailMatchesPathquoteAtBoundary holds the tail-bounded
// pointer builder to exact byte-for-byte parity with pathquote.Quote across the
// 64/65-rune cut boundary, escapes, multi-byte UTF-8, empty segments, deep
// trees and long single-segment ancestor keys.
func TestDecode_PointerTailMatchesPathquoteAtBoundary(t *testing.T) {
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

type rewoundBeforeRawFallback struct {
	Gone  *omittedInner  `json:"g,omitempty"`
	Extra jsontext.Value `json:",embed"`
}

type rewoundNestedBeforeRawFallback struct {
	Gone  *shaped        `json:"g,omitempty"`
	Extra jsontext.Value `json:",embed"`
}

type rewoundBeforeRawPointerFallback struct {
	Gone  *omittedInner   `json:"g,omitempty"`
	Extra *jsontext.Value `json:",embed"`
}

type rewoundSibling struct {
	Gone *omittedInner `json:"gone,omitempty"`
}

type siblingBeforeRawFallback struct {
	First rewoundSibling `json:"first"`
	Extra jsontext.Value `json:",embed"`
}

type embeddedRawBase struct {
	Extra jsontext.Value `json:",embed"`
}

// embeddedBaseRawFallback places embeddedRawBase after Gone so Gone rewinds
// before Extra writes.
type embeddedBaseRawFallback struct {
	Gone *omittedInner `json:"g,omitempty"`
	embeddedRawBase
}

type outerWithRawThenStruct struct {
	First  rewoundBeforeRawFallback `json:"first"`
	Second omittedInner             `json:"second"`
}

type nilPointerHolder struct {
	Nested *omittedInner `json:"q"`
}

type rawFallbackWithNilEmbeddedField struct {
	*nilPointerHolder

	Gone  *omittedInner  `json:"g,omitempty"`
	Extra jsontext.Value `json:",embed"`
}

type mapFallbackShadowsRaw struct {
	embeddedRawBase

	Entries map[string]omittedInner `json:",embed"`
}

// TestDecode_RewoundOmitEmptyDoesNotPoisonRawEmbeddedFallback holds objects
// written by an embedded jsontext.Value fallback to carrying no Go struct type
// even when an earlier omitempty struct field was written and unwound at the
// exact same byte offset.
func TestDecode_RewoundOmitEmptyDoesNotPoisonRawEmbeddedFallback(t *testing.T) {
	t.Parallel()
	const none = "no default"
	t.Run("direct raw fallback and silent false negative", func(t *testing.T) {
		t.Parallel()
		first := rewoundBeforeRawFallback{Gone: &omittedInner{}, Extra: jsontext.Value(`{"q":{}}`)}
		secondTrue := rewoundBeforeRawFallback{Gone: &omittedInner{}, Extra: jsontext.Value(`{"q":{"on":true}}`)}
		secondFalse := rewoundBeforeRawFallback{Gone: &omittedInner{}, Extra: jsontext.Value(`{"q":{"on":false}}`)}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", none, `the default "true"`)},
			reportBetweenValues(t, first, secondTrue)), "(-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", none, `the default "false"`)},
			reportBetweenValues(t, first, secondFalse)), "(-want +got)")

		schema := options.Schema[rewoundBeforeRawFallback]{Versions: []options.Version[rewoundBeforeRawFallback]{
			{Defaults: rewoundBeforeRawFallback{Extra: jsontext.Value(`{"q":{}}`)}},
			{Defaults: rewoundBeforeRawFallback{Extra: jsontext.Value(`{"q":{"on":false}}`)}},
		}}
		_, _, report, err := options.Decode(schema, []byte(`{"version":1,"g":{}}`), behindCode)
		require.NoError(t, err)
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", none, `the default "false"`)}, report), "(-want +got)")
	})
	t.Run("nested object inside raw fallback", func(t *testing.T) {
		t.Parallel()
		first := rewoundNestedBeforeRawFallback{Gone: &shaped{Held: &heldName{}}, Extra: jsontext.Value(`{"q":{"held":{}}}`)}
		second := rewoundNestedBeforeRawFallback{Gone: &shaped{Held: &heldName{}}, Extra: jsontext.Value(`{"q":{"held":{"name":""}}}`)}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/held/name", none, `the default "\"\""`)},
			reportBetweenValues(t, first, second)), "(-want +got)")
	})
	t.Run("pointer to raw fallback", func(t *testing.T) {
		t.Parallel()
		rawFirst, rawSecond := jsontext.Value(`{"q":{}}`), jsontext.Value(`{"q":{"on":false}}`)
		first := rewoundBeforeRawPointerFallback{Gone: &omittedInner{}, Extra: &rawFirst}
		second := rewoundBeforeRawPointerFallback{Gone: &omittedInner{}, Extra: &rawSecond}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", none, `the default "false"`)},
			reportBetweenValues(t, first, second)), "(-want +got)")
	})
	t.Run("rewound inside earlier sibling struct", func(t *testing.T) {
		t.Parallel()
		first := siblingBeforeRawFallback{First: rewoundSibling{Gone: &omittedInner{}}, Extra: jsontext.Value(`{"pa":{}}`)}
		second := siblingBeforeRawFallback{First: rewoundSibling{Gone: &omittedInner{}}, Extra: jsontext.Value(`{"pa":{"on":false}}`)}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/pa/on", none, `the default "false"`)},
			reportBetweenValues(t, first, second)), "(-want +got)")
	})
	t.Run("embedded base holding raw fallback", func(t *testing.T) {
		t.Parallel()
		first := embeddedBaseRawFallback{Gone: &omittedInner{}, Extra: jsontext.Value(`{"q":{}}`)}
		second := embeddedBaseRawFallback{Gone: &omittedInner{}, Extra: jsontext.Value(`{"q":{"on":false}}`)}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", none, `the default "false"`)},
			reportBetweenValues(t, first, second)), "(-want +got)")
	})
	t.Run("sibling struct after raw fallback keeps its concrete type", func(t *testing.T) {
		t.Parallel()
		first := outerWithRawThenStruct{
			First: rewoundBeforeRawFallback{Gone: &omittedInner{}, Extra: jsontext.Value(`{"q":{}}`)},
		}
		second := outerWithRawThenStruct{
			First:  rewoundBeforeRawFallback{Gone: &omittedInner{}, Extra: jsontext.Value(`{"q":{"on":false}}`)},
			Second: omittedInner{On: true},
		}
		want := []ir.Diagnostic{
			line("/first/q/on", none, `the default "false"`),
			line("/second/on", `the default "false"`, `the default "true"`),
		}
		assert.Empty(t, cmp.Diff(want, reportBetweenValues(t, first, second)), "(-want +got)")
	})
	t.Run("nil embedded pointer field falls through to raw fallback while present field keeps type", func(t *testing.T) {
		t.Parallel()
		nilFirst := rawFallbackWithNilEmbeddedField{Gone: &omittedInner{}, Extra: jsontext.Value(`{"q":{}}`)}
		nilSecond := rawFallbackWithNilEmbeddedField{Gone: &omittedInner{}, Extra: jsontext.Value(`{"q":{"on":false}}`)}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", none, `the default "false"`)},
			reportBetweenValues(t, nilFirst, nilSecond)), "(-want +got)")

		presentFirst := rawFallbackWithNilEmbeddedField{nilPointerHolder: &nilPointerHolder{Nested: &omittedInner{}}}
		presentSecond := rawFallbackWithNilEmbeddedField{nilPointerHolder: &nilPointerHolder{Nested: &omittedInner{On: true}}}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", `the default "false"`, `the default "true"`)},
			reportBetweenValues(t, presentFirst, presentSecond)), "(-want +got)")
	})
	t.Run("shallower map fallback shadows deeper raw fallback", func(t *testing.T) {
		t.Parallel()
		mapFirst := mapFallbackShadowsRaw{
			Entries: map[string]omittedInner{"k": {}},
			Extra:   jsontext.Value(`{"k":{}}`),
		}
		mapSecond := mapFallbackShadowsRaw{
			Entries: map[string]omittedInner{"k": {On: true}},
			Extra:   jsontext.Value(`{"k":{}}`),
		}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/k/on", `the default "false"`, `the default "true"`)},
			reportBetweenValues(t, mapFirst, mapSecond)), "(-want +got)")
	})
}

// ShadowNilInner is an exported embedded pointer struct whose omitted string
// field statically shadows a deeper embedded int field of the same JSON name.
type ShadowNilInner struct {
	Value string `json:"x,omitempty"`
}

// ShadowDeepInner holds a deeper int field shadowed by ShadowNilInner.
type ShadowDeepInner struct {
	Value int `json:"x,omitzero"`
}

// ShadowDeepWrap embeds ShadowDeepInner one level deeper than ShadowNilInner.
type ShadowDeepWrap struct {
	ShadowDeepInner
}

type staticNilShadowOuter struct {
	*ShadowNilInner
	ShadowDeepWrap

	Extra map[string]any `json:",embed"`
}

type untaggedValue struct {
	Value int
}

type ambiguousUntaggedInt struct {
	Field int
}

type ambiguousUntaggedString struct {
	Field string
}

type ambiguousWithFallback struct {
	ambiguousUntaggedInt
	ambiguousUntaggedString

	Extra map[string]any `json:",embed"`
}

type deepBoolField struct {
	Field bool
}

type deepBoolWrap struct {
	deepBoolField
}

type cancelledShadowsDeeper struct {
	ambiguousUntaggedInt
	ambiguousUntaggedString
	deepBoolWrap

	Extra map[string]any `json:",embed"`
}

type diamondShared struct {
	Value int `json:"val,omitzero"`
}

type diamondLeft struct {
	diamondShared
}

type diamondRight struct {
	diamondShared
}

type diamondWithFallback struct {
	diamondLeft
	diamondRight

	Extra map[string]any `json:",embed"`
}

type stringifiedNumbers struct {
	Count   int64   `json:"a,string,omitzero"`
	Ratio   float64 `json:"b,omitzero,string"`
	Pointer *int    `json:"p,string,omitzero"`
}

type alwaysWrittenStringified struct {
	Count int64   `json:"a,string"`
	Ratio float64 `json:"b,string"`
}

type omittedNestedStringified struct {
	Inner stringifiedNumbers `json:"inner,omitzero"`
}

type omittedSelfWritten struct {
	Inner selfWritten `json:"inner,omitzero"`
}

type ignoredBesideFallback struct {
	Ignored int            `json:"-"`
	Extra   map[string]any `json:",embed"`
}

type shadowedInner struct {
	Value int `json:"value,omitzero"`
}

type shadowsEmbeddedField struct {
	shadowedInner

	Value string `json:"value,omitempty"`
}

// TestDecode_MatchesJSONv2StructFieldLayout holds omitted-field resolution to
// Go 1.27 encoding/json/v2's static level-by-level layout rules: nil-pointer
// shadowing, explicit-tag precedence, same-depth and diamond cancellation,
// numeric ",string" encoding, ignored "-" fields, depth shadowing and omitted
// custom marshalers.
func TestDecode_MatchesJSONv2StructFieldLayout(t *testing.T) {
	t.Parallel()
	const none = "no default"
	t.Run("static nil-pointer shadowing blocks deeper field", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/x", none, `the default "\"v\""`)},
			reportOf(t, staticNilShadowOuter{}, staticNilShadowOuter{ShadowNilInner: &ShadowNilInner{Value: "v"}})), "(-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/x", none, `the default "0"`)},
			reportBetweenValues(t, staticNilShadowOuter{}, staticNilShadowOuter{Extra: map[string]any{"x": 0}})), "(-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/x", none, `the default "1"`)},
			reportBetweenValues(t, staticNilShadowOuter{}, staticNilShadowOuter{Extra: map[string]any{"x": 1}})), "(-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/x", `the default "\"\""`, `the default "\"v\""`)},
			reportBetweenValues(t, staticNilShadowOuter{ShadowNilInner: &ShadowNilInner{}},
				staticNilShadowOuter{ShadowNilInner: &ShadowNilInner{Value: "v"}})), "(-want +got)")
	})
	t.Run("explicit JSON tag wins at same depth", func(t *testing.T) {
		t.Parallel()
		taggedType := reflect.StructOf([]reflect.StructField{
			{Name: "Value", Type: reflect.TypeFor[string](), Tag: `json:"Value,omitempty"`},
		})
		for _, order := range []struct {
			name     string
			fields   []reflect.StructField
			setIndex int
		}{
			{
				name: "untagged before explicit",
				fields: []reflect.StructField{
					{Name: "Untagged", Type: reflect.TypeFor[untaggedValue](), Tag: `json:",embed"`},
					{Name: "Tagged", Type: taggedType, Tag: `json:",embed"`},
				},
				setIndex: 1,
			},
			{
				name: "explicit before untagged",
				fields: []reflect.StructField{
					{Name: "Tagged", Type: taggedType, Tag: `json:",embed"`},
					{Name: "Untagged", Type: reflect.TypeFor[untaggedValue](), Tag: `json:",embed"`},
				},
				setIndex: 0,
			},
		} {
			t.Run(order.name, func(t *testing.T) {
				t.Parallel()
				outerType := reflect.StructOf(order.fields)
				first := reflect.Zero(outerType).Interface()
				secondValue := reflect.New(outerType).Elem()
				secondValue.Field(order.setIndex).Field(0).SetString("s")
				assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/Value", `the default "\"\""`, `the default "\"s\""`)},
					reportBetweenValues(t, first, secondValue.Interface())), "(-want +got)")
			})
		}
	})
	t.Run("same-depth ambiguity cancels and shadows deeper depth", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/Field", none, `the default "0"`)},
			reportOf(t, ambiguousWithFallback{}, ambiguousWithFallback{Extra: map[string]any{"Field": 0}})), "(-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/Field", none, `the default "1"`)},
			reportOf(t, ambiguousWithFallback{}, ambiguousWithFallback{Extra: map[string]any{"Field": 1}})), "(-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/Field", none, `the default "true"`)},
			reportOf(t, cancelledShadowsDeeper{}, cancelledShadowsDeeper{Extra: map[string]any{"Field": true}})), "(-want +got)")

		explicitInt := reflect.StructOf([]reflect.StructField{
			{Name: "Value", Type: reflect.TypeFor[int](), Tag: `json:"x,omitzero"`},
		})
		explicitString := reflect.StructOf([]reflect.StructField{
			{Name: "Value", Type: reflect.TypeFor[string](), Tag: `json:"x,omitempty"`},
		})
		twoExplicitType := reflect.StructOf([]reflect.StructField{
			{Name: "First", Type: explicitInt, Tag: `json:",embed"`},
			{Name: "Second", Type: explicitString, Tag: `json:",embed"`},
			{Name: "Extra", Type: reflect.TypeFor[map[string]any](), Tag: `json:",embed"`},
		})
		first := reflect.Zero(twoExplicitType).Interface()
		secondZero := reflect.New(twoExplicitType).Elem()
		secondZero.Field(2).Set(reflect.ValueOf(map[string]any{"x": 0}))
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/x", none, `the default "0"`)},
			reportBetweenValues(t, first, secondZero.Interface())), "(-want +got)")
	})
	t.Run("diamond embed cancels and falls through to fallback", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/val", none, `the default "0"`)},
			reportOf(t, diamondWithFallback{}, diamondWithFallback{Extra: map[string]any{"val": 0}})), "(-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/val", none, `the default "7"`)},
			reportOf(t, diamondWithFallback{}, diamondWithFallback{Extra: map[string]any{"val": 7}})), "(-want +got)")
	})
	t.Run("numeric string tag option stringifies omitted zeros", func(t *testing.T) {
		t.Parallel()
		pointed := 7
		set := stringifiedNumbers{Count: 5, Ratio: 1.5, Pointer: &pointed}
		wantForward := []ir.Diagnostic{
			line("/a", `the default "\"0\""`, `the default "\"5\""`),
			line("/b", `the default "\"0\""`, `the default "\"1.5\""`),
			line("/p", none, `the default "\"7\""`),
		}
		wantReverse := []ir.Diagnostic{
			line("/a", `the default "\"5\""`, `the default "\"0\""`),
			line("/b", `the default "\"1.5\""`, `the default "\"0\""`),
			line("/p", `the default "\"7\""`, none),
		}
		assert.Empty(t, cmp.Diff(wantForward, reportOf(t, stringifiedNumbers{}, set)), "(-want +got)")
		assert.Empty(t, cmp.Diff(wantReverse, reportOf(t, set, stringifiedNumbers{})), "(-want +got)")
		assert.Empty(t, reportBetweenValues(t, stringifiedNumbers{}, alwaysWrittenStringified{}),
			"omitted stringified zeros match explicitly written stringified zeros")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/inner/a", `the default "\"0\""`, `the default "\"5\""`)},
			reportOf(t, omittedNestedStringified{}, omittedNestedStringified{Inner: stringifiedNumbers{Count: 5}})), "(-want +got)")
	})
	t.Run("omitted custom marshaler with matching field name reports no default", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/inner/x", none, `the default "1"`)},
			reportOf(t, omittedSelfWritten{}, omittedSelfWritten{Inner: selfWritten{Value: 1}})), "(-want +got)")
	})
	t.Run("ignored dash tag beside fallback holding dash key", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/-", none, `the default "0"`)},
			reportOf(t, ignoredBesideFallback{}, ignoredBesideFallback{Extra: map[string]any{"-": 0}})), "(-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/-", none, `the default "1"`)},
			reportOf(t, ignoredBesideFallback{}, ignoredBesideFallback{Extra: map[string]any{"-": 1}})), "(-want +got)")
	})
	t.Run("outer field shadows embedded field of another Go type", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/value", `the default "\"\""`, `the default "\"v\""`)},
			reportOf(t, shadowsEmbeddedField{}, shadowsEmbeddedField{Value: "v"})), "(-want +got)")
	})
	t.Run("reusing pre-encoded values concurrently stays race-free", func(t *testing.T) {
		t.Parallel()
		before, err := options.Encode(shadowsEmbeddedField{})
		require.NoError(t, err)
		after, err := options.Encode(shadowsEmbeddedField{Value: "v"})
		require.NoError(t, err)
		want := []ir.Diagnostic{line("/value", `the default "\"\""`, `the default "\"v\""`)}
		for i := range 4 {
			t.Run(strconv.Itoa(i), func(t *testing.T) {
				t.Parallel()
				got, reportErr := options.ReportBetween(before, after, 1, 2, behindCode)
				require.NoError(t, reportErr)
				assert.Empty(t, cmp.Diff(want, got), "(-want +got)")
			})
		}
	})
}

type multiDiamondLeaf struct {
	LeafFlag bool `json:"leafFlag,omitzero"`
}

type multiDiamondMid struct {
	multiDiamondLeaf

	MidCount int `json:"midCount,omitzero"`
}

type multiDiamondLeft struct {
	multiDiamondMid
}

type multiDiamondRight struct {
	multiDiamondMid
}

type multiDiamondOuter struct {
	multiDiamondLeft
	multiDiamondRight

	Extra map[string]any `json:",embed"`
}

type multiDiamondRawLeaf struct {
	LeafNested omittedInner `json:"leafNested"`
}

type multiDiamondRawMid struct {
	multiDiamondRawLeaf

	MidNested omittedInner `json:"midObj"`
}

type multiDiamondRawLeft struct {
	multiDiamondRawMid
}

type multiDiamondRawRight struct {
	multiDiamondRawMid
}

type multiDiamondRawOuter struct {
	multiDiamondRawLeft
	multiDiamondRawRight

	Rewind *omittedInner  `json:"rewind,omitempty"`
	Extra  jsontext.Value `json:",embed"`
}

type diamondDepthLeaf struct {
	LeafFlag bool `json:"leafFlag,omitzero"`
}

type diamondDepth0 struct {
	Leaf     *diamondDepthLeaf `json:",embed"`
	MidCount int               `json:"midCount,omitzero"`
}

type (
	diamondDepth1 struct {
		Left, Right *diamondDepth0 `json:",embed"`
	}
	diamondDepth2 struct {
		Left, Right *diamondDepth1 `json:",embed"`
	}
	diamondDepth3 struct {
		Left, Right *diamondDepth2 `json:",embed"`
	}
	diamondDepth4 struct {
		Left, Right *diamondDepth3 `json:",embed"`
	}
	diamondDepth5 struct {
		Left, Right *diamondDepth4 `json:",embed"`
	}
	diamondDepth6 struct {
		Left, Right *diamondDepth5 `json:",embed"`
	}
	diamondDepth7 struct {
		Left, Right *diamondDepth6 `json:",embed"`
	}
	diamondDepth8 struct {
		Left, Right *diamondDepth7 `json:",embed"`
	}
	diamondDepth9 struct {
		Left, Right *diamondDepth8 `json:",embed"`
	}
	diamondDepth10 struct {
		Left, Right *diamondDepth9 `json:",embed"`
	}
	diamondDepth11 struct {
		Left, Right *diamondDepth10 `json:",embed"`
	}
	diamondDepth12 struct {
		Left, Right *diamondDepth11 `json:",embed"`
	}
	diamondDepth13 struct {
		Left, Right *diamondDepth12 `json:",embed"`
	}
	diamondDepth14 struct {
		Left, Right *diamondDepth13 `json:",embed"`
	}
	diamondDepth15 struct {
		Left, Right *diamondDepth14 `json:",embed"`
	}
	diamondDepth16 struct {
		Left, Right *diamondDepth15 `json:",embed"`
	}
	diamondDepth17 struct {
		Left, Right *diamondDepth16 `json:",embed"`
	}
	diamondDepth18 struct {
		Left, Right *diamondDepth17 `json:",embed"`
	}
)

// populateLeftDiamondChain allocates a chain along field 0 (Left) down to the
// leaf struct and sets LeafFlag on the bottom leaf.
func populateLeftDiamondChain(rootType reflect.Type, depth int, leafFlag bool) any {
	root := reflect.New(rootType).Elem()
	cursor := root
	for range depth + 1 {
		nextPointer := reflect.New(cursor.Field(0).Type().Elem())
		cursor.Field(0).Set(nextPointer)
		cursor = nextPointer.Elem()
	}
	cursor.Field(0).SetBool(leafFlag)
	return root.Interface()
}

type mapFallbackEmbed struct {
	Entries map[string]omittedInner `json:",embed"`
}

type rawFallbackEmbed struct {
	Raw jsontext.Value `json:",embed"`
}

type deepRawFallbackWrap struct {
	rawFallbackEmbed
}

type countingObjectMarshaler struct {
	calls *int
}

func (marshaler countingObjectMarshaler) MarshalJSON() ([]byte, error) {
	if marshaler.calls != nil {
		*marshaler.calls++
	}
	return []byte(`{"on":true}`), nil
}

type countingObjectWrapper struct {
	Marker countingObjectMarshaler `json:"marker"`
}

type cancelledMapThenRawFallback struct {
	mapFallbackEmbed
	rawFallbackEmbed
	deepRawFallbackWrap

	Flag  bool                   `json:"flag,omitzero"`
	Query omittedInner           `json:"q"`
	Check *countingObjectWrapper `json:"check,omitempty"`
}

type cancelledRawThenMapFallback struct {
	rawFallbackEmbed
	mapFallbackEmbed
	deepRawFallbackWrap

	Flag  bool                   `json:"flag,omitzero"`
	Query omittedInner           `json:"q"`
	Check *countingObjectWrapper `json:"check,omitempty"`
}

type diamondMidDirectRaw struct {
	rawFallbackEmbed

	Raw jsontext.Value `json:",embed"`
}

type diamondMidDirectRawLeft struct {
	diamondMidDirectRaw
}

type diamondMidDirectRawRight struct {
	diamondMidDirectRaw
}

type diamondCancelledRawFallback struct {
	diamondMidDirectRawLeft
	diamondMidDirectRawRight

	Flag  bool                   `json:"flag,omitzero"`
	Query omittedInner           `json:"q"`
	Check *countingObjectWrapper `json:"check,omitempty"`
}

// TestDecode_MatchesJSONv2DiamondAndFallbackCancellation holds struct layout
// resolution to Go 1.27 encoding/json/v2's visitChildren BFS and same-depth
// fallback cancellation: multi-level diamonds cancel Mid's direct fields while
// keeping Leaf's live, deep pointer diamonds complete without exponential
// blowup, and two same-depth fallbacks cancel and shadow deeper raw fallbacks.
func TestDecode_MatchesJSONv2DiamondAndFallbackCancellation(t *testing.T) {
	t.Parallel()
	const none = "no default"
	t.Run("multi-level diamond cancels mid fields while leaf stays live", func(t *testing.T) {
		t.Parallel()
		var first multiDiamondOuter
		secondLeaf := multiDiamondOuter{
			multiDiamondLeft: multiDiamondLeft{
				multiDiamondMid: multiDiamondMid{
					multiDiamondLeaf: multiDiamondLeaf{LeafFlag: true},
				},
			},
		}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/leafFlag", `the default "false"`, `the default "true"`)},
			reportOf(t, first, secondLeaf)), "leaf stays live (-want +got)")

		secondMidZero := multiDiamondOuter{Extra: map[string]any{"midCount": 0}}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/midCount", none, `the default "0"`)},
			reportOf(t, first, secondMidZero)), "mid cancels (-want +got)")
	})
	t.Run("multi-level diamond beside raw embedded fallback", func(t *testing.T) {
		t.Parallel()
		var firstLeaf multiDiamondRawOuter
		secondLeaf := multiDiamondRawOuter{
			multiDiamondRawLeft: multiDiamondRawLeft{
				multiDiamondRawMid: multiDiamondRawMid{
					multiDiamondRawLeaf: multiDiamondRawLeaf{LeafNested: omittedInner{On: true}},
				},
			},
		}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/leafNested/on", `the default "false"`, `the default "true"`)},
			reportBetweenValues(t, firstLeaf, secondLeaf)), "live leaf keeps concrete type (-want +got)")

		firstMidRaw := multiDiamondRawOuter{Rewind: &omittedInner{}, Extra: jsontext.Value(`{"midObj":{}}`)}
		secondMidRaw := multiDiamondRawOuter{Rewind: &omittedInner{}, Extra: jsontext.Value(`{"midObj":{"on":false}}`)}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/midObj/on", none, `the default "false"`)},
			reportBetweenValues(t, firstMidRaw, secondMidRaw)), "cancelled mid falls through to raw (-want +got)")
	})
	t.Run("depth-18 pointer diamond resolves without exponential blowup", func(t *testing.T) {
		t.Parallel()
		const depth = 18
		diamondType := reflect.TypeFor[diamondDepth18]()
		first := populateLeftDiamondChain(diamondType, depth, false)
		second := populateLeftDiamondChain(diamondType, depth, true)
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/leafFlag", `the default "false"`, `the default "true"`)},
			reportBetweenValues(t, first, second)), "(-want +got)")
	})
	t.Run("same-depth map and raw fallbacks cancel and shadow deeper raw fallback", func(t *testing.T) {
		t.Parallel()
		want := []ir.Diagnostic{
			line("/flag", `the default "false"`, `the default "true"`),
			line("/q/on", `the default "false"`, `the default "true"`),
		}
		var callsMapFirst int
		firstMap := cancelledMapThenRawFallback{
			Entries:             map[string]omittedInner{"entry": {}},
			Raw:                 jsontext.Value(`{"q":{}}`),
			deepRawFallbackWrap: deepRawFallbackWrap{rawFallbackEmbed: rawFallbackEmbed{Raw: jsontext.Value(`{"q":{}}`)}},
			Check:               &countingObjectWrapper{Marker: countingObjectMarshaler{calls: &callsMapFirst}},
		}
		secondMap := firstMap
		secondMap.Flag = true
		secondMap.Query = omittedInner{On: true}
		beforeMap, err := options.Encode(firstMap)
		require.NoError(t, err)
		afterMap, err := options.Encode(secondMap)
		require.NoError(t, err)
		callsMapFirst = 0
		reportMap, err := options.ReportBetween(beforeMap, afterMap, 1, 2, behindCode)
		require.NoError(t, err)
		assert.Empty(t, cmp.Diff(want, reportMap), "(-want +got)")
		assert.Equal(t, 0, callsMapFirst, "cancelled fallback must not activate raw-member omission checks")

		var callsRawFirst int
		firstRaw := cancelledRawThenMapFallback{
			Raw:                 jsontext.Value(`{"q":{}}`),
			Entries:             map[string]omittedInner{"entry": {}},
			deepRawFallbackWrap: deepRawFallbackWrap{rawFallbackEmbed: rawFallbackEmbed{Raw: jsontext.Value(`{"q":{}}`)}},
			Check:               &countingObjectWrapper{Marker: countingObjectMarshaler{calls: &callsRawFirst}},
		}
		secondRaw := firstRaw
		secondRaw.Flag = true
		secondRaw.Query = omittedInner{On: true}
		beforeRaw, err := options.Encode(firstRaw)
		require.NoError(t, err)
		afterRaw, err := options.Encode(secondRaw)
		require.NoError(t, err)
		callsRawFirst = 0
		reportRaw, err := options.ReportBetween(beforeRaw, afterRaw, 1, 2, behindCode)
		require.NoError(t, err)
		assert.Empty(t, cmp.Diff(want, reportRaw), "(-want +got)")
		assert.Equal(t, 0, callsRawFirst, "cancelled raw-then-map fallback must not activate raw-member omission checks")
	})
	t.Run("diamond-duplicated fallback cancels regardless of visitChildren and shadows deeper raw fallback", func(t *testing.T) {
		t.Parallel()
		populated := diamondMidDirectRaw{
			rawFallbackEmbed: rawFallbackEmbed{Raw: jsontext.Value(`{"q":{}}`)},
			Raw:              jsontext.Value(`{"q":{}}`),
		}
		want := []ir.Diagnostic{
			line("/flag", `the default "false"`, `the default "true"`),
			line("/q/on", `the default "false"`, `the default "true"`),
		}
		for _, tc := range []struct {
			name  string
			first diamondCancelledRawFallback
		}{
			{
				name: "both diamond branches populated",
				first: diamondCancelledRawFallback{
					diamondMidDirectRawLeft:  diamondMidDirectRawLeft{diamondMidDirectRaw: populated},
					diamondMidDirectRawRight: diamondMidDirectRawRight{diamondMidDirectRaw: populated},
				},
			},
			{
				name: "right diamond branch only populated",
				first: diamondCancelledRawFallback{
					diamondMidDirectRawRight: diamondMidDirectRawRight{diamondMidDirectRaw: populated},
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				var calls int
				first := tc.first
				first.Check = &countingObjectWrapper{Marker: countingObjectMarshaler{calls: &calls}}
				second := first
				second.Flag = true
				second.Query = omittedInner{On: true}
				before, err := options.Encode(first)
				require.NoError(t, err)
				after, err := options.Encode(second)
				require.NoError(t, err)
				calls = 0
				report, err := options.ReportBetween(before, after, 1, 2, behindCode)
				require.NoError(t, err)
				assert.Empty(t, cmp.Diff(want, report), "(-want +got)")
				assert.Equal(t, 0, calls, "diamond-cancelled fallback must not activate raw-member omission checks")
			})
		}
	})
}

type textMarshalerFlag struct {
	Enabled bool `json:"enabled,omitzero"`
}

var _ encoding.TextMarshaler = textMarshalerFlag{}

func (value textMarshalerFlag) MarshalText() ([]byte, error) {
	if !value.Enabled {
		return nil, nil
	}
	return []byte("on"), nil
}

type textAppenderFlag struct {
	Enabled bool `json:"enabled,omitzero"`
}

var _ encoding.TextAppender = (*textAppenderFlag)(nil)

func (value *textAppenderFlag) AppendText(buffer []byte) ([]byte, error) {
	if !value.Enabled {
		return buffer, nil
	}
	return append(buffer, "on"...), nil
}

type omittedTextMarshalerOuter struct {
	Item  textMarshalerFlag `json:"item,omitzero"`
	Extra jsontext.Value    `json:",embed"`
}

type omitEmptyTextMarshalerOuter struct {
	Item  *textMarshalerFlag `json:"item,omitempty"`
	Extra jsontext.Value     `json:",embed"`
}

type omittedTextAppenderOuter struct {
	Item  textAppenderFlag `json:"item,omitzero"`
	Extra jsontext.Value   `json:",embed"`
}

type omitEmptyTextAppenderOuter struct {
	Item  *textAppenderFlag `json:"item,omitempty"`
	Extra jsontext.Value    `json:",embed"`
}

// TestDecode_TreatsTextMarshalerAndTextAppenderStructsAsCustom holds structs
// implementing encoding.TextMarshaler or encoding.TextAppender to comparing
// whole against their text zero when omitted beside raw JSON holding matching
// keys, and reporting no default when both sides hold raw objects.
func TestDecode_TreatsTextMarshalerAndTextAppenderStructsAsCustom(t *testing.T) {
	t.Parallel()
	const none = "no default"
	t.Run("TextMarshaler omitted beside raw fallback", func(t *testing.T) {
		t.Parallel()
		var first omittedTextMarshalerOuter
		secondTrue := omittedTextMarshalerOuter{Extra: jsontext.Value(`{"item":{"enabled":true}}`)}
		secondFalse := omittedTextMarshalerOuter{Extra: jsontext.Value(`{"item":{"enabled":false}}`)}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/item", `the default "\"\""`, `the default "{\"enabled\":true}"`)},
			reportBetweenValues(t, first, secondTrue)), "(-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/item", `the default "\"\""`, `the default "{\"enabled\":false}"`)},
			reportBetweenValues(t, first, secondFalse)), "(-want +got)")

		emptyFirst := omitEmptyTextMarshalerOuter{Item: &textMarshalerFlag{}, Extra: jsontext.Value(`{"item":{}}`)}
		emptySecond := omitEmptyTextMarshalerOuter{Item: &textMarshalerFlag{}, Extra: jsontext.Value(`{"item":{"enabled":false}}`)}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/item/enabled", none, `the default "false"`)},
			reportBetweenValues(t, emptyFirst, emptySecond)), "(-want +got)")
	})
	t.Run("TextAppender omitted beside raw fallback", func(t *testing.T) {
		t.Parallel()
		var first omittedTextAppenderOuter
		secondTrue := omittedTextAppenderOuter{Extra: jsontext.Value(`{"item":{"enabled":true}}`)}
		secondFalse := omittedTextAppenderOuter{Extra: jsontext.Value(`{"item":{"enabled":false}}`)}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/item", `the default "\"\""`, `the default "{\"enabled\":true}"`)},
			reportBetweenValues(t, first, secondTrue)), "(-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/item", `the default "\"\""`, `the default "{\"enabled\":false}"`)},
			reportBetweenValues(t, first, secondFalse)), "(-want +got)")

		emptyFirst := omitEmptyTextAppenderOuter{Item: &textAppenderFlag{}, Extra: jsontext.Value(`{"item":{}}`)}
		emptySecond := omitEmptyTextAppenderOuter{Item: &textAppenderFlag{}, Extra: jsontext.Value(`{"item":{"enabled":false}}`)}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/item/enabled", none, `the default "false"`)},
			reportBetweenValues(t, emptyFirst, emptySecond)), "(-want +got)")
	})
}

type nonEmptyStructWithOmittedFlag struct {
	Keep string `json:"keep,omitempty"`
	On   bool   `json:"on,omitzero"`
}

type omitEmptyObjectSameName struct {
	Query *omittedInner  `json:"q,omitempty"`
	Extra jsontext.Value `json:",embed"`
}

type omitEmptyNonEmptyObjectSameName struct {
	Query *nonEmptyStructWithOmittedFlag `json:"q,omitempty"`
	Extra jsontext.Value                 `json:",embed"`
}

type keptEmptyObjectSameName struct {
	Query omittedInner   `json:"q"`
	Extra jsontext.Value `json:",embed"`
}

type omitEmptyNilPointerSameName struct {
	Query *omittedInner  `json:"q,omitempty"`
	Gone  *omittedInner  `json:"g,omitempty"`
	Extra jsontext.Value `json:",embed"`
}

type omitEmptyStringSameName struct {
	Query string         `json:"q,omitempty"`
	Gone  *omittedInner  `json:"g,omitempty"`
	Extra jsontext.Value `json:",embed"`
}

type omitEmptySliceSameName struct {
	Query []int          `json:"q,omitempty"`
	Gone  *omittedInner  `json:"g,omitempty"`
	Extra jsontext.Value `json:",embed"`
}

type omitZeroDefaultSameName struct {
	Gone  *omittedInner  `json:"g,omitempty"`
	Query *omittedInner  `json:"q,omitzero"`
	Extra jsontext.Value `json:",embed"`
}

type valueCustomZero struct {
	On   bool `json:"on,omitzero"`
	Note int  `json:"note,omitzero"`
}

func (value valueCustomZero) IsZero() bool { return !value.On }

type neverZeroStruct struct {
	On bool `json:"on,omitzero"`
}

func (neverZeroStruct) IsZero() bool { return false }

type pointerCustomZero struct {
	On   bool `json:"on,omitzero"`
	Note int  `json:"note,omitzero"`
}

func (value *pointerCustomZero) IsZero() bool { return !value.On }

type customZeroInterface interface {
	IsZero() bool
}

type omitZeroValueCustomSameName struct {
	Gone  *omittedInner   `json:"g,omitempty"`
	Query valueCustomZero `json:"q,omitzero"`
	Extra jsontext.Value  `json:",embed"`
}

type omitZeroNeverZeroSameName struct {
	Query neverZeroStruct `json:"q,omitzero"`
	Extra jsontext.Value  `json:",embed"`
}

type omitZeroPointerReceiverSameName struct {
	Gone  *omittedInner     `json:"g,omitempty"`
	Query pointerCustomZero `json:"q,omitzero"`
	Extra jsontext.Value    `json:",embed"`
}

type omitZeroPointerFieldSameName struct {
	Gone  *omittedInner      `json:"g,omitempty"`
	Query *pointerCustomZero `json:"q,omitzero"`
	Extra jsontext.Value     `json:",embed"`
}

type omitZeroInterfaceSameName struct {
	Gone  *omittedInner       `json:"g,omitempty"`
	Query customZeroInterface `json:"q,omitzero"`
	Extra jsontext.Value      `json:",embed"`
}

type anyHeldCustomZero struct {
	On     bool `json:"on,omitzero"`
	marker int
}

func (value anyHeldCustomZero) IsZero() bool { return !value.On }

type omitZeroAnyFieldSameName struct {
	Query any            `json:"q,omitzero"`
	Extra jsontext.Value `json:",embed"`
}

type sameNameOmitEmptyDecode struct {
	Query *omittedInner  `json:"q,omitempty"`
	Extra jsontext.Value `json:",embed"`
}

// UnmarshalJSON routes "q" into Extra while keeping Query as an empty struct
// pointer so options.Decode exercises an omitempty field sharing its JSON name
// with a raw embedded fallback.
func (config *sameNameOmitEmptyDecode) UnmarshalJSON(data []byte) error {
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if rawQuery, ok := fields["q"]; ok {
		config.Query = &omittedInner{}
		config.Extra = jsontext.Value(`{"q":` + string(rawQuery) + `}`)
	}
	return nil
}

type sameNameOmitZeroDecode struct {
	Gone  *omittedInner  `json:"g,omitempty"`
	Query *omittedInner  `json:"q,omitzero"`
	Extra jsontext.Value `json:",embed"`
}

// UnmarshalJSON routes "q" into Extra while keeping Query nil so options.Decode
// exercises an omitzero field sharing its JSON name with a raw embedded
// fallback after an earlier unwound omitempty member.
func (config *sameNameOmitZeroDecode) UnmarshalJSON(data []byte) error {
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if rawGone, ok := fields["g"]; ok {
		if err := json.Unmarshal(rawGone, &config.Gone); err != nil {
			return err
		}
	}
	if rawQuery, ok := fields["q"]; ok {
		config.Extra = jsontext.Value(`{"q":` + string(rawQuery) + `}`)
	}
	return nil
}

// TestDecode_OmittedFieldsBesideRawEmbeddedFallback holds omitted omitzero and
// omitempty struct fields sharing a JSON name with an embedded jsontext.Value
// fallback to treating the fallback object as raw JSON while preserving
// concrete struct types on non-omitted fields.
func TestDecode_OmittedFieldsBesideRawEmbeddedFallback(t *testing.T) {
	t.Parallel()
	const none = "no default"
	t.Run("omitempty empty object falls through to raw while non-empty keeps type", func(t *testing.T) {
		t.Parallel()
		first := omitEmptyObjectSameName{Query: &omittedInner{}, Extra: jsontext.Value(`{"q":{}}`)}
		second := omitEmptyObjectSameName{Query: &omittedInner{}, Extra: jsontext.Value(`{"q":{"on":false}}`)}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", none, `the default "false"`)},
			reportBetweenValues(t, first, second)), "(-want +got)")

		nonEmptyFirst := omitEmptyNonEmptyObjectSameName{Query: &nonEmptyStructWithOmittedFlag{Keep: "k"}}
		nonEmptySecond := omitEmptyNonEmptyObjectSameName{Query: &nonEmptyStructWithOmittedFlag{Keep: "k", On: true}}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", `the default "false"`, `the default "true"`)},
			reportBetweenValues(t, nonEmptyFirst, nonEmptySecond)), "(-want +got)")

		var keptFirst keptEmptyObjectSameName
		keptSecond := keptEmptyObjectSameName{Query: omittedInner{On: true}}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", `the default "false"`, `the default "true"`)},
			reportBetweenValues(t, keptFirst, keptSecond)), "non-omitempty empty struct keeps concrete type (-want +got)")
	})
	t.Run("omitempty nil pointer, empty string and empty slice fall through to raw", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", none, `the default "false"`)},
			reportBetweenValues(t,
				omitEmptyNilPointerSameName{Gone: &omittedInner{}, Extra: jsontext.Value(`{"q":{}}`)},
				omitEmptyNilPointerSameName{Gone: &omittedInner{}, Extra: jsontext.Value(`{"q":{"on":false}}`)},
			)), "nil pointer (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", none, `the default "false"`)},
			reportBetweenValues(t,
				omitEmptyStringSameName{Gone: &omittedInner{}, Extra: jsontext.Value(`{"q":{}}`)},
				omitEmptyStringSameName{Gone: &omittedInner{}, Extra: jsontext.Value(`{"q":{"on":false}}`)},
			)), "empty string (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", none, `the default "false"`)},
			reportBetweenValues(t,
				omitEmptySliceSameName{Gone: &omittedInner{}, Query: []int{}, Extra: jsontext.Value(`{"q":{}}`)},
				omitEmptySliceSameName{Gone: &omittedInner{}, Query: []int{}, Extra: jsontext.Value(`{"q":{"on":false}}`)},
			)), "empty slice (-want +got)")
	})
	t.Run("omitzero default zero and non-zero struct pointer", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", none, `the default "false"`)},
			reportBetweenValues(t,
				omitZeroDefaultSameName{Gone: &omittedInner{}, Extra: jsontext.Value(`{"q":{}}`)},
				omitZeroDefaultSameName{Gone: &omittedInner{}, Extra: jsontext.Value(`{"q":{"on":false}}`)},
			)), "nil pointer omitted by omitzero (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", `the default "false"`, `the default "true"`)},
			reportBetweenValues(t,
				omitZeroDefaultSameName{Query: &omittedInner{}},
				omitZeroDefaultSameName{Query: &omittedInner{On: true}},
			)), "non-nil pointer kept by omitzero (-want +got)")
	})
	t.Run("omitzero custom IsZero value, pointer, interface and any fields", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", none, `the default "false"`)},
			reportBetweenValues(t,
				omitZeroValueCustomSameName{Gone: &omittedInner{}, Query: valueCustomZero{Note: 1}, Extra: jsontext.Value(`{"q":{}}`)},
				omitZeroValueCustomSameName{Gone: &omittedInner{}, Query: valueCustomZero{Note: 1}, Extra: jsontext.Value(`{"q":{"on":false}}`)},
			)), "value-receiver IsZero returning true despite non-zero Note (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", `the default "false"`, `the default "true"`)},
			reportBetweenValues(t,
				omitZeroNeverZeroSameName{},
				omitZeroNeverZeroSameName{Query: neverZeroStruct{On: true}},
			)), "value-receiver IsZero returning false despite zero struct (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", none, `the default "false"`)},
			reportBetweenValues(t,
				omitZeroPointerReceiverSameName{Gone: &omittedInner{}, Query: pointerCustomZero{Note: 1}, Extra: jsontext.Value(`{"q":{}}`)},
				omitZeroPointerReceiverSameName{Gone: &omittedInner{}, Query: pointerCustomZero{Note: 1}, Extra: jsontext.Value(`{"q":{"on":false}}`)},
			)), "pointer-receiver IsZero on value field (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", none, `the default "false"`)},
			reportBetweenValues(t,
				omitZeroPointerFieldSameName{Gone: &omittedInner{}, Query: nil, Extra: jsontext.Value(`{"q":{}}`)},
				omitZeroPointerFieldSameName{Gone: &omittedInner{}, Query: nil, Extra: jsontext.Value(`{"q":{"on":false}}`)},
			)), "nil pointer implementing IsZero (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", none, `the default "false"`)},
			reportBetweenValues(t,
				omitZeroPointerFieldSameName{Gone: &omittedInner{}, Query: &pointerCustomZero{Note: 1}, Extra: jsontext.Value(`{"q":{}}`)},
				omitZeroPointerFieldSameName{Gone: &omittedInner{}, Query: &pointerCustomZero{Note: 1}, Extra: jsontext.Value(`{"q":{"on":false}}`)},
			)), "non-nil pointer implementing IsZero (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", none, `the default "false"`)},
			reportBetweenValues(t,
				omitZeroInterfaceSameName{Gone: &omittedInner{}, Query: nil, Extra: jsontext.Value(`{"q":{}}`)},
				omitZeroInterfaceSameName{Gone: &omittedInner{}, Query: nil, Extra: jsontext.Value(`{"q":{"on":false}}`)},
			)), "nil IsZero interface (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", none, `the default "false"`)},
			reportBetweenValues(t,
				omitZeroInterfaceSameName{Gone: &omittedInner{}, Query: (*pointerCustomZero)(nil), Extra: jsontext.Value(`{"q":{}}`)},
				omitZeroInterfaceSameName{Gone: &omittedInner{}, Query: (*pointerCustomZero)(nil), Extra: jsontext.Value(`{"q":{"on":false}}`)},
			)), "typed-nil pointer inside IsZero interface (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", none, `the default "false"`)},
			reportBetweenValues(t,
				omitZeroInterfaceSameName{Gone: &omittedInner{}, Query: valueCustomZero{Note: 1}, Extra: jsontext.Value(`{"q":{}}`)},
				omitZeroInterfaceSameName{Gone: &omittedInner{}, Query: valueCustomZero{Note: 1}, Extra: jsontext.Value(`{"q":{"on":false}}`)},
			)), "non-nil value inside IsZero interface (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", `the default "false"`, `the default "true"`)},
			reportBetweenValues(t,
				omitZeroAnyFieldSameName{Query: anyHeldCustomZero{marker: 1}},
				omitZeroAnyFieldSameName{Query: anyHeldCustomZero{On: true, marker: 1}},
			)), "any field ignores dynamic IsZero (-want +got)")
	})
	t.Run("public options.Decode reports silent false negative for same-name omitted fields", func(t *testing.T) {
		t.Parallel()
		omitEmptySchema := options.Schema[sameNameOmitEmptyDecode]{Versions: []options.Version[sameNameOmitEmptyDecode]{
			{Defaults: sameNameOmitEmptyDecode{Query: &omittedInner{}, Extra: jsontext.Value(`{"q":{}}`)}},
			{Defaults: sameNameOmitEmptyDecode{Query: &omittedInner{}, Extra: jsontext.Value(`{"q":{"on":false}}`)}},
		}}
		_, _, reportEmpty, err := options.Decode(omitEmptySchema, []byte(`{"version":1}`), behindCode)
		require.NoError(t, err)
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", none, `the default "false"`)}, reportEmpty), "omitempty (-want +got)")

		omitZeroSchema := options.Schema[sameNameOmitZeroDecode]{Versions: []options.Version[sameNameOmitZeroDecode]{
			{Defaults: sameNameOmitZeroDecode{Extra: jsontext.Value(`{"q":{}}`)}},
			{Defaults: sameNameOmitZeroDecode{Extra: jsontext.Value(`{"q":{"on":false}}`)}},
		}}
		_, _, reportZero, err := options.Decode(omitZeroSchema, []byte(`{"version":1,"g":{}}`), behindCode)
		require.NoError(t, err)
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", none, `the default "false"`)}, reportZero), "omitzero (-want +got)")
	})
	t.Run("pointer fallback, nil embedded fallback, and escaped keys", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", none, `the default "false"`)},
			reportBetweenValues(t,
				omitEmptyObjectSameName{Query: &omittedInner{}, Extra: jsontext.Value(`{"\u0071":{}}`)},
				omitEmptyObjectSameName{Query: &omittedInner{}, Extra: jsontext.Value(`{"\u0071":{"on":false}}`)},
			)), "escaped key in raw fallback (-want +got)")

		type pointerRawFallback struct {
			Query *omittedInner   `json:"q,omitempty"`
			Extra *jsontext.Value `json:",embed"`
		}
		emptyRaw := jsontext.Value(`{"q":{}}`)
		falseRaw := jsontext.Value(`{"q":{"on":false}}`)
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", none, `the default "false"`)},
			reportBetweenValues(t,
				pointerRawFallback{Query: &omittedInner{}, Extra: &emptyRaw},
				pointerRawFallback{Query: &omittedInner{}, Extra: &falseRaw},
			)), "non-nil pointer raw fallback (-want +got)")
		type nilPointerRawFallback struct {
			Query *nonEmptyStructWithOmittedFlag `json:"q,omitempty"`
			Extra *jsontext.Value                `json:",embed"`
		}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", `the default "false"`, `the default "true"`)},
			reportBetweenValues(t,
				nilPointerRawFallback{Query: &nonEmptyStructWithOmittedFlag{Keep: "k"}, Extra: nil},
				nilPointerRawFallback{Query: &nonEmptyStructWithOmittedFlag{Keep: "k", On: true}, Extra: nil},
			)), "nil pointer raw fallback (-want +got)")

		type embeddedRawHolder struct {
			Extra jsontext.Value `json:",embed"`
		}
		type nilEmbeddedRawHolder struct {
			Holder *embeddedRawHolder `json:",embed"`
			Query  omittedInner       `json:"q"`
		}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/q/on", `the default "false"`, `the default "true"`)},
			reportBetweenValues(t,
				nilEmbeddedRawHolder{},
				nilEmbeddedRawHolder{Query: omittedInner{On: true}},
			)), "nil embedded pointer to raw fallback (-want +got)")
	})
}

type explicitBoolInner struct {
	On bool `json:"on"`
}

type valueDelegatingMarshaler struct {
	Inner     omittedInner
	WriteZero bool
}

var _ json.MarshalerTo = valueDelegatingMarshaler{}

func (marshaler valueDelegatingMarshaler) MarshalJSONTo(encoder *jsontext.Encoder) error {
	if marshaler.WriteZero {
		return json.MarshalEncode(encoder, explicitBoolInner{On: marshaler.Inner.On})
	}
	return json.MarshalEncode(encoder, marshaler.Inner)
}

func (marshaler *valueDelegatingMarshaler) UnmarshalJSONFrom(decoder *jsontext.Decoder) error {
	var raw map[string]bool
	if err := json.UnmarshalDecode(decoder, &raw); err != nil {
		return err
	}
	on, ok := raw["on"]
	marshaler.Inner.On = on
	marshaler.WriteZero = ok && !on
	return nil
}

type pointerDelegatingMarshaler struct {
	Inner     omittedInner
	WriteZero bool
}

var _ json.MarshalerTo = (*pointerDelegatingMarshaler)(nil)

func (marshaler *pointerDelegatingMarshaler) MarshalJSONTo(encoder *jsontext.Encoder) error {
	if marshaler.WriteZero {
		return json.MarshalEncode(encoder, explicitBoolInner{On: marshaler.Inner.On})
	}
	return json.MarshalEncode(encoder, marshaler.Inner)
}

type nestedDelegatingMarshaler struct {
	Nested    omittedInner
	WriteZero bool
}

var _ json.MarshalerTo = nestedDelegatingMarshaler{}

func (marshaler nestedDelegatingMarshaler) MarshalJSONTo(encoder *jsontext.Encoder) error {
	if err := encoder.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	if err := encoder.WriteToken(jsontext.String("nested")); err != nil {
		return err
	}
	if marshaler.WriteZero {
		if err := json.MarshalEncode(encoder, explicitBoolInner{On: marshaler.Nested.On}); err != nil {
			return err
		}
	} else if err := json.MarshalEncode(encoder, marshaler.Nested); err != nil {
		return err
	}
	return encoder.WriteToken(jsontext.EndObject)
}

type customDelegatingMap map[string]omittedInner

var _ json.MarshalerTo = customDelegatingMap(nil)

func (entries customDelegatingMap) MarshalJSONTo(encoder *jsontext.Encoder) error {
	return json.MarshalEncode(encoder, map[string]omittedInner(entries))
}

type valueDelegatingOuter struct {
	Custom valueDelegatingMarshaler `json:"custom"`
}

type pointerReceiverValueFieldOuter struct {
	Custom pointerDelegatingMarshaler `json:"custom"`
}

type pointerFieldDelegatingOuter struct {
	Custom *pointerDelegatingMarshaler `json:"custom,omitzero"`
}

type nestedDelegatingOuter struct {
	Custom  nestedDelegatingMarshaler `json:"custom"`
	Sibling omittedInner              `json:"sibling"`
}

type customDelegatingMapOuter struct {
	Entries customDelegatingMap `json:"entries"`
	Sibling omittedInner        `json:"sibling"`
}

type siblingAfterEmptyValueCustom struct {
	First  *valueDelegatingMarshaler `json:"a,omitempty"`
	Second omittedInner              `json:"b"`
}

type siblingAfterEmptyPointerCustom struct {
	First  *pointerDelegatingMarshaler `json:"a,omitempty"`
	Second omittedInner                `json:"b"`
}

type siblingAfterEmptyMapCustom struct {
	First  customDelegatingMap `json:"a,omitempty"`
	Second omittedInner        `json:"b"`
}

type anyHeldCustomOuter struct {
	Value any `json:"value"`
}

type typedInterfaceCustomOuter struct {
	Value json.MarshalerTo `json:"value,omitzero"`
}

// TestDecode_TreatsMarshalerToDelegatingViaMarshalEncodeAsOpaque holds custom
// json.MarshalerTo types delegating to structs or maps through MarshalEncode
// to staying opaque at the same offset and beneath nested objects, while a
// sibling following an unwound omitempty custom marshaler keeps its struct.
func TestDecode_TreatsMarshalerToDelegatingViaMarshalEncodeAsOpaque(t *testing.T) {
	t.Parallel()
	const none = "no default"

	t.Run("value receiver delegating at field, root, and public Decode", func(t *testing.T) {
		t.Parallel()
		var firstField valueDelegatingOuter
		secondFieldTrue := valueDelegatingOuter{Custom: valueDelegatingMarshaler{Inner: omittedInner{On: true}}}
		secondFieldFalse := valueDelegatingOuter{Custom: valueDelegatingMarshaler{WriteZero: true}}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/custom/on", none, `the default "true"`)},
			reportBetweenValues(t, firstField, secondFieldTrue)), "field true (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/custom/on", none, `the default "false"`)},
			reportBetweenValues(t, firstField, secondFieldFalse)), "field explicit false (-want +got)")

		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/on", none, `the default "true"`)},
			reportBetweenValues(t, valueDelegatingMarshaler{}, valueDelegatingMarshaler{Inner: omittedInner{On: true}})),
			"root true (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/on", none, `the default "false"`)},
			reportBetweenValues(t, valueDelegatingMarshaler{}, valueDelegatingMarshaler{WriteZero: true})),
			"root explicit false (-want +got)")

		schema := options.Schema[valueDelegatingOuter]{Versions: []options.Version[valueDelegatingOuter]{
			{Defaults: valueDelegatingOuter{}},
			{Defaults: valueDelegatingOuter{Custom: valueDelegatingMarshaler{WriteZero: true}}},
		}}
		_, _, report, err := options.Decode(schema, []byte(`{"version":1}`), behindCode)
		require.NoError(t, err)
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/custom/on", none, `the default "false"`)}, report), "Decode (-want +got)")
	})

	t.Run("pointer receiver delegating as value field, pointer field, and root", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/custom/on", none, `the default "true"`)},
			reportBetweenValues(t,
				pointerReceiverValueFieldOuter{},
				pointerReceiverValueFieldOuter{Custom: pointerDelegatingMarshaler{Inner: omittedInner{On: true}}},
			)), "value field with pointer receiver (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/custom/on", none, `the default "false"`)},
			reportBetweenValues(t,
				pointerReceiverValueFieldOuter{},
				pointerReceiverValueFieldOuter{Custom: pointerDelegatingMarshaler{WriteZero: true}},
			)), "value field explicit false (-want +got)")

		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/custom/on", none, `the default "true"`)},
			reportBetweenValues(t,
				pointerFieldDelegatingOuter{Custom: &pointerDelegatingMarshaler{}},
				pointerFieldDelegatingOuter{Custom: &pointerDelegatingMarshaler{Inner: omittedInner{On: true}}},
			)), "pointer field true (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/custom/on", none, `the default "false"`)},
			reportBetweenValues(t,
				pointerFieldDelegatingOuter{Custom: &pointerDelegatingMarshaler{}},
				pointerFieldDelegatingOuter{Custom: &pointerDelegatingMarshaler{WriteZero: true}},
			)), "pointer field explicit false (-want +got)")

		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/on", none, `the default "true"`)},
			reportBetweenValues(t,
				&pointerDelegatingMarshaler{},
				&pointerDelegatingMarshaler{Inner: omittedInner{On: true}},
			)), "root pointer (-want +got)")
	})

	t.Run("nested object written via MarshalEncode stays opaque while later sibling keeps struct", func(t *testing.T) {
		t.Parallel()
		var first nestedDelegatingOuter
		secondTrue := nestedDelegatingOuter{
			Custom:  nestedDelegatingMarshaler{Nested: omittedInner{On: true}},
			Sibling: omittedInner{On: true},
		}
		wantTrue := []ir.Diagnostic{
			line("/custom/nested/on", none, `the default "true"`),
			line("/sibling/on", `the default "false"`, `the default "true"`),
		}
		assert.Empty(t, cmp.Diff(wantTrue, reportBetweenValues(t, first, secondTrue)), "field true (-want +got)")

		secondFalse := nestedDelegatingOuter{Custom: nestedDelegatingMarshaler{WriteZero: true}}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/custom/nested/on", none, `the default "false"`)},
			reportBetweenValues(t, first, secondFalse)), "field explicit false (-want +got)")

		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/nested/on", none, `the default "true"`)},
			reportBetweenValues(t, nestedDelegatingMarshaler{}, nestedDelegatingMarshaler{Nested: omittedInner{On: true}})),
			"root nested (-want +got)")
	})

	t.Run("named map MarshalerTo delegating to underlying map keeps entry structs opaque", func(t *testing.T) {
		t.Parallel()
		first := customDelegatingMapOuter{Entries: customDelegatingMap{"k": {}}}
		second := customDelegatingMapOuter{
			Entries: customDelegatingMap{"k": {On: true}},
			Sibling: omittedInner{On: true},
		}
		want := []ir.Diagnostic{
			line("/entries/k/on", none, `the default "true"`),
			line("/sibling/on", `the default "false"`, `the default "true"`),
		}
		assert.Empty(t, cmp.Diff(want, reportBetweenValues(t, first, second)), "field map (-want +got)")

		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/k/on", none, `the default "true"`)},
			reportBetweenValues(t, customDelegatingMap{"k": {}}, customDelegatingMap{"k": {On: true}})),
			"root map (-want +got)")
	})

	t.Run("unwound omitempty MarshalerTo followed by same-offset sibling preserves sibling struct", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/b/on", `the default "false"`, `the default "true"`)},
			reportBetweenValues(t,
				siblingAfterEmptyValueCustom{First: &valueDelegatingMarshaler{}},
				siblingAfterEmptyValueCustom{First: &valueDelegatingMarshaler{}, Second: omittedInner{On: true}},
			)), "value receiver omitempty (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/b/on", `the default "false"`, `the default "true"`)},
			reportBetweenValues(t,
				siblingAfterEmptyPointerCustom{First: &pointerDelegatingMarshaler{}},
				siblingAfterEmptyPointerCustom{First: &pointerDelegatingMarshaler{}, Second: omittedInner{On: true}},
			)), "pointer receiver omitempty (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/b/on", `the default "false"`, `the default "true"`)},
			reportBetweenValues(t,
				siblingAfterEmptyMapCustom{First: customDelegatingMap{}},
				siblingAfterEmptyMapCustom{First: customDelegatingMap{}, Second: omittedInner{On: true}},
			)), "named map omitempty (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/b/on", none, `the default "false"`)},
			reportBetweenValues(t,
				customAfterEmptyPlain{First: &omittedInner{}},
				customAfterEmptyPlain{First: &omittedInner{}, Second: valueDelegatingMarshaler{WriteZero: true}},
			)), "unwound plain struct before same-offset MarshalerTo (-want +got)")
	})

	t.Run("interface-held custom marshalers stay opaque while plain structs keep type", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/value/on", none, `the default "true"`)},
			reportBetweenValues(t,
				anyHeldCustomOuter{Value: valueDelegatingMarshaler{}},
				anyHeldCustomOuter{Value: valueDelegatingMarshaler{Inner: omittedInner{On: true}}},
			)), "any value receiver (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/value/on", none, `the default "true"`)},
			reportBetweenValues(t,
				anyHeldCustomOuter{Value: &pointerDelegatingMarshaler{}},
				anyHeldCustomOuter{Value: &pointerDelegatingMarshaler{Inner: omittedInner{On: true}}},
			)), "any pointer receiver (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/value/on", `the default "false"`, `the default "true"`)},
			reportBetweenValues(t,
				anyHeldCustomOuter{Value: omittedInner{}},
				anyHeldCustomOuter{Value: omittedInner{On: true}},
			)), "any plain struct (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/value/on", none, `the default "true"`)},
			reportBetweenValues(t,
				typedInterfaceCustomOuter{Value: valueDelegatingMarshaler{}},
				typedInterfaceCustomOuter{Value: valueDelegatingMarshaler{Inner: omittedInner{On: true}}},
			)), "typed MarshalerTo interface (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/value/on", none, `the default "true"`)},
			reportBetweenValues(t,
				typedInterfaceCustomOuter{},
				typedInterfaceCustomOuter{Value: &pointerDelegatingMarshaler{Inner: omittedInner{On: true}}},
			)), "nil MarshalerTo interface (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/value", `the default "null"`, `the default "{\"on\":true}"`)},
			reportBetweenValues(t,
				typedInterfaceCustomOuter{Value: (*pointerDelegatingMarshaler)(nil)},
				typedInterfaceCustomOuter{Value: &pointerDelegatingMarshaler{Inner: omittedInner{On: true}}},
			)), "typed-nil pointer in MarshalerTo interface (-want +got)")
	})
}

type customAfterEmptyPlain struct {
	First  *omittedInner            `json:"a,omitempty"`
	Second valueDelegatingMarshaler `json:"b"`
}

var errDecliningMarshalerFailed = errors.New("declining marshaler failed")

type decliningValueMarshaler struct {
	Label string       `json:"label,omitempty"`
	Value int          `json:"a,omitzero"`
	Inner omittedInner `json:"inner,omitzero"`
	Fail  bool         `json:"fail,omitzero"`
}

var _ json.MarshalerTo = decliningValueMarshaler{}

func (marshaler decliningValueMarshaler) MarshalJSONTo(*jsontext.Encoder) error {
	if marshaler.Fail {
		return errDecliningMarshalerFailed
	}
	return errors.ErrUnsupported
}

type decliningPointerMarshaler struct {
	Value int `json:"a,omitzero"`
}

var _ json.MarshalerTo = (*decliningPointerMarshaler)(nil)

func (*decliningPointerMarshaler) MarshalJSONTo(*jsontext.Encoder) error {
	return errors.ErrUnsupported
}

type decliningWithMarshalJSON struct {
	Value     int  `json:"a,omitzero"`
	WriteZero bool `json:"writeZero,omitzero"`
}

var (
	_ json.MarshalerTo = decliningWithMarshalJSON{}
	_ json.Marshaler   = decliningWithMarshalJSON{}
)

func (decliningWithMarshalJSON) MarshalJSONTo(*jsontext.Encoder) error {
	return errors.ErrUnsupported
}

func (marshaler decliningWithMarshalJSON) MarshalJSON() ([]byte, error) {
	if marshaler.Value == 0 && !marshaler.WriteZero {
		return []byte(`{}`), nil
	}
	return json.Marshal(struct {
		Value int `json:"a"`
	}{Value: marshaler.Value})
}

type countingDecliningInner struct {
	calls *int
	Value int `json:"a,omitzero"`
}

var _ json.MarshalerTo = countingDecliningInner{}

func (marshaler countingDecliningInner) MarshalJSONTo(*jsontext.Encoder) error {
	if marshaler.calls != nil {
		*marshaler.calls++
	}
	return errors.ErrUnsupported
}

type delegatingToDeclining struct {
	Inner countingDecliningInner
}

var _ json.MarshalerTo = delegatingToDeclining{}

func (marshaler delegatingToDeclining) MarshalJSONTo(encoder *jsontext.Encoder) error {
	return json.MarshalEncode(encoder, marshaler.Inner)
}

type decliningValueOuter struct {
	Inner decliningValueMarshaler `json:"inner"`
}

type decliningPointerOuter struct {
	Inner *decliningPointerMarshaler `json:"inner,omitzero"`
}

type decliningWithMarshalJSONOuter struct {
	Inner decliningWithMarshalJSON `json:"inner"`
}

// TestDecode_HandlesMarshalerToErrUnsupportedAndErrors holds json.MarshalerTo
// implementations returning errors.ErrUnsupported to recording default struct
// fields when falling back to struct encoding, staying opaque when falling back
// to json.Marshaler, and propagating other errors from Decode and Encode.
func TestDecode_HandlesMarshalerToErrUnsupportedAndErrors(t *testing.T) {
	t.Parallel()
	const none = "no default"

	t.Run("ErrUnsupported falls back to struct encoding and reports omitted zero defaults", func(t *testing.T) {
		t.Parallel()
		var first decliningValueOuter
		second := decliningValueOuter{Inner: decliningValueMarshaler{
			Value: 7,
			Label: "hi",
			Inner: omittedInner{On: true},
		}}
		want := []ir.Diagnostic{
			line("/inner/a", `the default "0"`, `the default "7"`),
			line("/inner/inner/on", `the default "false"`, `the default "true"`),
			line("/inner/label", `the default "\"\""`, `the default "\"hi\""`),
		}
		assert.Empty(t, cmp.Diff(want, reportBetweenValues(t, first, second)), "value receiver field (-want +got)")

		schema := options.Schema[decliningValueOuter]{Versions: []options.Version[decliningValueOuter]{
			{Defaults: first},
			{Defaults: second},
		}}
		_, stated, report, err := options.Decode(schema, []byte(`{"version":1}`), behindCode)
		require.NoError(t, err)
		assert.Equal(t, 1, stated)
		assert.Empty(t, cmp.Diff(want, report), "Decode (-want +got)")

		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/inner/a", `the default "0"`, `the default "3"`)},
			reportBetweenValues(t,
				decliningPointerOuter{Inner: &decliningPointerMarshaler{}},
				decliningPointerOuter{Inner: &decliningPointerMarshaler{Value: 3}},
			)), "pointer receiver field (-want +got)")

		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/a", `the default "0"`, `the default "5"`)},
			reportBetweenValues(t, decliningValueMarshaler{}, decliningValueMarshaler{Value: 5})),
			"root declining struct (-want +got)")
	})

	t.Run("ErrUnsupported on type also implementing MarshalJSON stays opaque", func(t *testing.T) {
		t.Parallel()
		var first decliningWithMarshalJSONOuter
		secondNonZero := decliningWithMarshalJSONOuter{Inner: decliningWithMarshalJSON{Value: 4}}
		secondZero := decliningWithMarshalJSONOuter{Inner: decliningWithMarshalJSON{WriteZero: true}}

		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/inner/a", none, `the default "4"`)},
			reportBetweenValues(t, first, secondNonZero)), "non-zero fallback (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/inner/a", none, `the default "0"`)},
			reportBetweenValues(t, first, secondZero)), "explicit zero fallback (-want +got)")
	})

	t.Run("nested declining MarshalerTo inside MarshalerTo runs once and stays opaque", func(t *testing.T) {
		t.Parallel()
		var calls int
		first := delegatingToDeclining{Inner: countingDecliningInner{calls: &calls}}
		second := delegatingToDeclining{Inner: countingDecliningInner{Value: 9}}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/a", none, `the default "9"`)},
			reportBetweenValues(t, first, second)), "nested declining stays opaque (-want +got)")
		assert.Equal(t, 1, calls, "inner declining MarshalJSONTo must run once under customDepth")
	})

	t.Run("non-ErrUnsupported error propagates cleanly from Encode and Decode", func(t *testing.T) {
		t.Parallel()
		_, encodeErr := options.Encode(decliningValueOuter{Inner: decliningValueMarshaler{Fail: true}})
		require.ErrorIs(t, encodeErr, errDecliningMarshalerFailed)

		schema := options.Schema[decliningValueOuter]{Versions: []options.Version[decliningValueOuter]{
			{Defaults: decliningValueOuter{}},
			{Defaults: decliningValueOuter{Inner: decliningValueMarshaler{Value: 1}}},
		}}
		got, stated, report, decodeErr := options.Decode(schema, []byte(`{"version":1,"inner":{"fail":true}}`), behindCode)
		require.ErrorIs(t, decodeErr, errDecliningMarshalerFailed)
		assert.ErrorContains(t, decodeErr, "upgrade report from options version 1")
		assert.Zero(t, stated)
		assert.Empty(t, report)
		assert.Empty(t, cmp.Diff(decliningValueOuter{}, got), "(-want +got)")
	})
}

var (
	countedZeroProbes        atomic.Int64
	errZeroMarshalerToFailed = errors.New("zero marshaler failed")
)

type decliningOmitZeroSiblingMarshaler struct {
	Changed   int `json:"changed,omitzero"`
	Unchanged int `json:"unchanged"`
	Extra     int `json:"extra"`
}

var _ json.MarshalerTo = decliningOmitZeroSiblingMarshaler{}

func (marshaler decliningOmitZeroSiblingMarshaler) MarshalJSONTo(*jsontext.Encoder) error {
	if marshaler == (decliningOmitZeroSiblingMarshaler{}) {
		countedZeroProbes.Add(1)
	}
	return errors.ErrUnsupported
}

type decliningOmitZeroSiblingOuter struct {
	Inner  decliningOmitZeroSiblingMarshaler `json:"inner,omitzero"`
	Second decliningOmitZeroSiblingMarshaler `json:"second,omitzero"`
}

type decliningOmitZeroPointerReceiverOuter struct {
	Inner decliningPointerMarshaler `json:"inner,omitzero"`
}

type opaqueOmitZeroMarshalerTo struct {
	Changed   int `json:"changed,omitzero"`
	Unchanged int `json:"unchanged"`
}

var _ json.MarshalerTo = opaqueOmitZeroMarshalerTo{}

func (marshaler opaqueOmitZeroMarshalerTo) MarshalJSONTo(encoder *jsontext.Encoder) error {
	return encoder.WriteValue(fmt.Appendf(nil, `{"changed":%d,"unchanged":%d}`, marshaler.Changed, marshaler.Unchanged))
}

type opaqueOmitZeroMarshalerToOuter struct {
	Inner opaqueOmitZeroMarshalerTo `json:"inner,omitzero"`
}

type opaqueEmptyOmitZeroMarshalerTo struct {
	Changed   int `json:"changed,omitzero"`
	Unchanged int `json:"unchanged"`
}

var _ json.MarshalerTo = opaqueEmptyOmitZeroMarshalerTo{}

func (marshaler opaqueEmptyOmitZeroMarshalerTo) MarshalJSONTo(encoder *jsontext.Encoder) error {
	if marshaler == (opaqueEmptyOmitZeroMarshalerTo{}) {
		return encoder.WriteValue(jsontext.Value(`{}`))
	}
	return encoder.WriteValue(fmt.Appendf(nil, `{"changed":%d,"unchanged":%d}`, marshaler.Changed, marshaler.Unchanged))
}

type opaqueEmptyOmitZeroMarshalerToOuter struct {
	Inner opaqueEmptyOmitZeroMarshalerTo `json:"inner,omitzero"`
}

type decliningWithMarshalJSONOmitZeroOuter struct {
	Inner decliningWithMarshalJSON `json:"inner,omitzero"`
}

type failingZeroMarshalerTo struct {
	Value int `json:"value,omitzero"`
}

var _ json.MarshalerTo = failingZeroMarshalerTo{}

func (marshaler failingZeroMarshalerTo) MarshalJSONTo(*jsontext.Encoder) error {
	if marshaler.Value == 0 {
		return errZeroMarshalerToFailed
	}
	return errors.ErrUnsupported
}

type failingZeroOmitZeroOuter struct {
	Inner failingZeroMarshalerTo `json:"inner,omitzero"`
}

type mutatingValueZeroMarshalerTo struct {
	Value int `json:"value,omitzero"`
}

var _ json.MarshalerTo = mutatingValueZeroMarshalerTo{}

func (marshaler mutatingValueZeroMarshalerTo) MarshalJSONTo(encoder *jsontext.Encoder) error {
	if marshaler.Value == 0 {
		if err := encoder.WriteToken(jsontext.Null); err != nil {
			return err
		}
		return errors.ErrUnsupported
	}
	return errors.ErrUnsupported
}

type mutatingValueZeroOmitZeroOuter struct {
	Inner mutatingValueZeroMarshalerTo `json:"inner,omitzero"`
}

type mutatingOpenZeroMarshalerTo struct {
	Value int `json:"value,omitzero"`
}

var _ json.MarshalerTo = mutatingOpenZeroMarshalerTo{}

func (marshaler mutatingOpenZeroMarshalerTo) MarshalJSONTo(encoder *jsontext.Encoder) error {
	if marshaler.Value == 0 {
		if err := encoder.WriteToken(jsontext.BeginObject); err != nil {
			return err
		}
		return errors.ErrUnsupported
	}
	return errors.ErrUnsupported
}

type mutatingOpenZeroOmitZeroOuter struct {
	Inner mutatingOpenZeroMarshalerTo `json:"inner,omitzero"`
}

// TestDecode_ProbesOmittedMarshalerToStructs holds omitted omitzero and
// omitempty json.MarshalerTo struct fields to probing their zero value once per
// type: falling back to field defaults on clean ErrUnsupported without false
// positives on unchanged siblings, comparing non-empty custom zeros whole,
// staying opaque on empty-object custom marshalers, and returning errors when
// the zero probe fails or mutates the encoder.
func TestDecode_ProbesOmittedMarshalerToStructs(t *testing.T) {
	t.Parallel()
	const none = "no default"

	t.Run("value-receiver ErrUnsupported in omitzero reports changed field and caches probe per type", func(t *testing.T) {
		t.Parallel()
		var first decliningOmitZeroSiblingOuter
		second := decliningOmitZeroSiblingOuter{
			Inner:  decliningOmitZeroSiblingMarshaler{Changed: 7},
			Second: decliningOmitZeroSiblingMarshaler{Changed: 9},
		}
		wantForward := []ir.Diagnostic{
			line("/inner/changed", `the default "0"`, `the default "7"`),
			line("/second/changed", `the default "0"`, `the default "9"`),
		}
		wantReverse := []ir.Diagnostic{
			line("/inner/changed", `the default "7"`, `the default "0"`),
			line("/second/changed", `the default "9"`, `the default "0"`),
		}

		before, err := options.Encode(first)
		require.NoError(t, err)
		after, err := options.Encode(second)
		require.NoError(t, err)

		probesBefore := countedZeroProbes.Load()
		gotForward, err := options.ReportBetween(before, after, 1, 2, behindCode)
		require.NoError(t, err)
		assert.Empty(t, cmp.Diff(wantForward, gotForward), "forward (-want +got)")
		assert.Equal(t, int64(1), countedZeroProbes.Load()-probesBefore,
			"zero MarshalerTo probe must be cached per type across sibling fields")

		gotReverse, err := options.ReportBetween(after, before, 1, 2, behindCode)
		require.NoError(t, err)
		assert.Empty(t, cmp.Diff(wantReverse, gotReverse), "reverse (-want +got)")

		schema := options.Schema[decliningOmitZeroSiblingOuter]{Versions: []options.Version[decliningOmitZeroSiblingOuter]{
			{Defaults: first},
			{Defaults: second},
		}}
		_, stated, report, err := options.Decode(schema, []byte(`{"version":1}`), behindCode)
		require.NoError(t, err)
		assert.Equal(t, 1, stated)
		assert.Empty(t, cmp.Diff(wantForward, report), "Decode (-want +got)")
	})

	t.Run("pointer-receiver ErrUnsupported in omitempty and omitzero reports omitted zero default", func(t *testing.T) {
		t.Parallel()
		wantForward := []ir.Diagnostic{line("/inner/a", `the default "0"`, `the default "3"`)}
		wantReverse := []ir.Diagnostic{line("/inner/a", `the default "3"`, `the default "0"`)}

		omitEmptyOuterType := reflect.StructOf([]reflect.StructField{{
			Name: "Inner",
			Type: reflect.TypeFor[decliningPointerMarshaler](),
			Tag:  `json:"inner,omitempty"`,
		}})
		firstOmitEmpty := reflect.Zero(omitEmptyOuterType).Interface()
		encodedZero, err := json.Marshal(firstOmitEmpty)
		require.NoError(t, err)
		require.Equal(t, `{}`, string(encodedZero), "omitempty must omit empty declining struct")

		secondOmitEmptyValue := reflect.New(omitEmptyOuterType).Elem()
		secondOmitEmptyValue.Field(0).Set(reflect.ValueOf(decliningPointerMarshaler{Value: 3}))
		secondOmitEmpty := secondOmitEmptyValue.Interface()

		assert.Empty(t, cmp.Diff(wantForward, reportBetweenValues(t, firstOmitEmpty, secondOmitEmpty)), "omitempty forward (-want +got)")
		assert.Empty(t, cmp.Diff(wantReverse, reportBetweenValues(t, secondOmitEmpty, firstOmitEmpty)), "omitempty reverse (-want +got)")

		var firstOmitZero decliningOmitZeroPointerReceiverOuter
		secondOmitZero := decliningOmitZeroPointerReceiverOuter{Inner: decliningPointerMarshaler{Value: 3}}
		assert.Empty(t, cmp.Diff(wantForward, reportBetweenValues(t, firstOmitZero, secondOmitZero)), "omitzero forward (-want +got)")
		assert.Empty(t, cmp.Diff(wantReverse, reportBetweenValues(t, secondOmitZero, firstOmitZero)), "omitzero reverse (-want +got)")

		schema := options.Schema[decliningOmitZeroPointerReceiverOuter]{Versions: []options.Version[decliningOmitZeroPointerReceiverOuter]{
			{Defaults: firstOmitZero},
			{Defaults: secondOmitZero},
		}}
		_, stated, report, err := options.Decode(schema, []byte(`{"version":1}`), behindCode)
		require.NoError(t, err)
		assert.Equal(t, 1, stated)
		assert.Empty(t, cmp.Diff(wantForward, report), "Decode (-want +got)")
	})

	t.Run("non-empty custom MarshalerTo compares whole while empty-object custom marshalers stay opaque", func(t *testing.T) {
		t.Parallel()
		var firstOpaque opaqueOmitZeroMarshalerToOuter
		secondOpaque := opaqueOmitZeroMarshalerToOuter{Inner: opaqueOmitZeroMarshalerTo{Changed: 4}}
		wantWholeForward := []ir.Diagnostic{
			line("/inner", `the default "{\"changed\":0,\"unchanged\":0}"`, `the default "{\"changed\":4,\"unchanged\":0}"`),
		}
		wantWholeReverse := []ir.Diagnostic{
			line("/inner", `the default "{\"changed\":4,\"unchanged\":0}"`, `the default "{\"changed\":0,\"unchanged\":0}"`),
		}
		assert.Empty(t, cmp.Diff(wantWholeForward, reportBetweenValues(t, firstOpaque, secondOpaque)), "non-empty zero compares whole forward (-want +got)")
		assert.Empty(t, cmp.Diff(wantWholeReverse, reportBetweenValues(t, secondOpaque, firstOpaque)), "non-empty zero compares whole reverse (-want +got)")

		var firstEmptyOpaque opaqueEmptyOmitZeroMarshalerToOuter
		secondEmptyOpaque := opaqueEmptyOmitZeroMarshalerToOuter{Inner: opaqueEmptyOmitZeroMarshalerTo{Changed: 4}}
		wantEmptyOpaque := []ir.Diagnostic{
			line("/inner/changed", none, `the default "4"`),
			line("/inner/unchanged", none, `the default "0"`),
		}
		assert.Empty(t, cmp.Diff(wantEmptyOpaque, reportBetweenValues(t, firstEmptyOpaque, secondEmptyOpaque)), "empty-object zero stays opaque (-want +got)")

		var firstDual decliningWithMarshalJSONOmitZeroOuter
		secondDual := decliningWithMarshalJSONOmitZeroOuter{Inner: decliningWithMarshalJSON{Value: 4}}
		secondDualZero := decliningWithMarshalJSONOmitZeroOuter{Inner: decliningWithMarshalJSON{WriteZero: true}}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/inner/a", none, `the default "4"`)},
			reportBetweenValues(t, firstDual, secondDual)), "dual marshaler non-zero stays opaque (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/inner/a", none, `the default "0"`)},
			reportBetweenValues(t, firstDual, secondDualZero)), "dual marshaler zero stays opaque (-want +got)")
	})

	t.Run("omitzero zero probe returning a real error fails ReportBetween and Decode", func(t *testing.T) {
		t.Parallel()
		var first failingZeroOmitZeroOuter
		second := failingZeroOmitZeroOuter{Inner: failingZeroMarshalerTo{Value: 1}}

		before, err := options.Encode(first)
		require.NoError(t, err)
		after, err := options.Encode(second)
		require.NoError(t, err)

		_, forwardErr := options.ReportBetween(before, after, 1, 2, behindCode)
		require.ErrorIs(t, forwardErr, errZeroMarshalerToFailed)
		_, reverseErr := options.ReportBetween(after, before, 1, 2, behindCode)
		require.ErrorIs(t, reverseErr, errZeroMarshalerToFailed)

		schema := options.Schema[failingZeroOmitZeroOuter]{Versions: []options.Version[failingZeroOmitZeroOuter]{
			{Defaults: first},
			{Defaults: second},
		}}
		got, stated, report, decodeErr := options.Decode(schema, []byte(`{"version":1}`), behindCode)
		require.ErrorIs(t, decodeErr, errZeroMarshalerToFailed)
		assert.ErrorContains(t, decodeErr, "upgrade report from options version 1")
		assert.Zero(t, stated)
		assert.Empty(t, report)
		assert.Empty(t, cmp.Diff(failingZeroOmitZeroOuter{}, got), "(-want +got)")
	})

	t.Run("omitzero zero probe mutating encoder before ErrUnsupported fails ReportBetween and Decode", func(t *testing.T) {
		t.Parallel()
		const wantMutationText = "MarshalJSONTo mutated encoder before returning ErrUnsupported"

		var firstValue mutatingValueZeroOmitZeroOuter
		secondValue := mutatingValueZeroOmitZeroOuter{Inner: mutatingValueZeroMarshalerTo{Value: 1}}
		beforeValue, err := options.Encode(firstValue)
		require.NoError(t, err)
		afterValue, err := options.Encode(secondValue)
		require.NoError(t, err)

		_, reportValueErr := options.ReportBetween(beforeValue, afterValue, 1, 2, behindCode)
		require.Error(t, reportValueErr)
		assert.ErrorContains(t, reportValueErr, wantMutationText)
		assert.False(t, strings.HasSuffix(reportValueErr.Error(), "."), "error must be unpunctuated: %q", reportValueErr.Error())

		_, reverseValueErr := options.ReportBetween(afterValue, beforeValue, 1, 2, behindCode)
		require.Error(t, reverseValueErr)
		assert.ErrorContains(t, reverseValueErr, wantMutationText)

		valueSchema := options.Schema[mutatingValueZeroOmitZeroOuter]{Versions: []options.Version[mutatingValueZeroOmitZeroOuter]{
			{Defaults: firstValue},
			{Defaults: secondValue},
		}}
		gotValue, statedValue, reportValue, decodeValueErr := options.Decode(valueSchema, []byte(`{"version":1}`), behindCode)
		require.Error(t, decodeValueErr)
		assert.ErrorContains(t, decodeValueErr, wantMutationText)
		assert.ErrorContains(t, decodeValueErr, "upgrade report from options version 1")
		assert.Zero(t, statedValue)
		assert.Empty(t, reportValue)
		assert.Empty(t, cmp.Diff(mutatingValueZeroOmitZeroOuter{}, gotValue), "(-want +got)")

		var firstOpen mutatingOpenZeroOmitZeroOuter
		secondOpen := mutatingOpenZeroOmitZeroOuter{Inner: mutatingOpenZeroMarshalerTo{Value: 1}}
		beforeOpen, err := options.Encode(firstOpen)
		require.NoError(t, err)
		afterOpen, err := options.Encode(secondOpen)
		require.NoError(t, err)

		_, reportOpenErr := options.ReportBetween(beforeOpen, afterOpen, 1, 2, behindCode)
		require.Error(t, reportOpenErr)
		assert.ErrorContains(t, reportOpenErr, wantMutationText)

		openSchema := options.Schema[mutatingOpenZeroOmitZeroOuter]{Versions: []options.Version[mutatingOpenZeroOmitZeroOuter]{
			{Defaults: firstOpen},
			{Defaults: secondOpen},
		}}
		gotOpen, statedOpen, reportOpen, decodeOpenErr := options.Decode(openSchema, []byte(`{"version":1}`), behindCode)
		require.Error(t, decodeOpenErr)
		assert.ErrorContains(t, decodeOpenErr, wantMutationText)
		assert.Zero(t, statedOpen)
		assert.Empty(t, reportOpen)
		assert.Empty(t, cmp.Diff(mutatingOpenZeroOmitZeroOuter{}, gotOpen), "(-want +got)")
	})
}

type nestedCount struct {
	Count int `json:"count"`
}

type nonOmittableNullInner struct {
	Dynamic        any            `json:"dynamic"`
	Raw            jsontext.Value `json:"raw"`
	Pointer        *int           `json:"pointer"`
	Nested         *nestedCount   `json:"nested"`
	OmittableZero  *nestedCount   `json:"omittableZero,omitzero"`
	OmittableEmpty *nestedCount   `json:"omittableEmpty,omitempty"`
	Entries        map[string]int `json:"entries"`
	Active         int            `json:"active,omitzero"`
}

type nonOmittableNullOuter struct {
	Inner nonOmittableNullInner `json:"inner,omitzero"`
}

type omittedPrimitiveHolder struct {
	Value int `json:"value,omitzero"`
}

type objectFieldHolder struct {
	Value nestedCount `json:"value"`
}

type omittedMapHolder struct {
	Entries map[string]int `json:"entries,omitempty"`
}

// TestDecode_PreservesNonOmittableNullDefaultsAndComparesNonEmptyOmittedWhole
// holds omitted omitzero structs to preserving non-omittable null defaults
// without false positives (including when null is written explicitly),
// comparing non-omittable nil struct pointers and omitted primitives whole
// against objects, and walking omittable struct pointers and omitted maps by
// member.
func TestDecode_PreservesNonOmittableNullDefaultsAndComparesNonEmptyOmittedWhole(t *testing.T) {
	t.Parallel()
	const none = "no default"

	t.Run("unchanged non-omittable pointer, jsontext.Value, and any produce no false positives", func(t *testing.T) {
		t.Parallel()
		var zeroOuter nonOmittableNullOuter
		activeOuter := nonOmittableNullOuter{Inner: nonOmittableNullInner{Active: 1}}
		wantForward := []ir.Diagnostic{line("/inner/active", `the default "0"`, `the default "1"`)}
		wantReverse := []ir.Diagnostic{line("/inner/active", `the default "1"`, `the default "0"`)}

		assert.Empty(t, cmp.Diff(wantForward, reportBetweenValues(t, zeroOuter, activeOuter)), "forward (-want +got)")
		assert.Empty(t, cmp.Diff(wantReverse, reportBetweenValues(t, activeOuter, zeroOuter)), "reverse (-want +got)")

		forwardSchema := options.Schema[nonOmittableNullOuter]{Versions: []options.Version[nonOmittableNullOuter]{
			{Defaults: zeroOuter},
			{Defaults: activeOuter},
		}}
		for _, raw := range []string{
			`{"version":1}`,
			`{"version":1,"inner":{"pointer":null}}`,
			`{"version":1,"inner":{"pointer":null,"nested":null}}`,
		} {
			_, stated, report, err := options.Decode(forwardSchema, []byte(raw), behindCode)
			require.NoError(t, err, raw)
			assert.Equal(t, 1, stated, raw)
			assert.Empty(t, cmp.Diff(wantForward, report), "Decode forward %s (-want +got)", raw)
		}

		reverseSchema := options.Schema[nonOmittableNullOuter]{Versions: []options.Version[nonOmittableNullOuter]{
			{Defaults: activeOuter},
			{Defaults: zeroOuter},
		}}
		for _, raw := range []string{
			`{"version":1}`,
			`{"version":1,"inner":{"pointer":null}}`,
		} {
			_, stated, report, err := options.Decode(reverseSchema, []byte(raw), behindCode)
			require.NoError(t, err, raw)
			assert.Equal(t, 1, stated, raw)
			assert.Empty(t, cmp.Diff(wantReverse, report), "Decode reverse %s (-want +got)", raw)
		}

		five := 5
		pointerOuter := nonOmittableNullOuter{Inner: nonOmittableNullInner{Pointer: &five}}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/inner/pointer", `the default "null"`, `the default "5"`)},
			reportBetweenValues(t, zeroOuter, pointerOuter)), "null to value (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/inner/pointer", `the default "5"`, `the default "null"`)},
			reportBetweenValues(t, pointerOuter, zeroOuter)), "value to null (-want +got)")
		pointerSchema := options.Schema[nonOmittableNullOuter]{Versions: []options.Version[nonOmittableNullOuter]{
			{Defaults: pointerOuter},
			{Defaults: zeroOuter},
		}}
		_, _, clearedReport, err := options.Decode(pointerSchema, []byte(`{"version":1,"inner":{"pointer":null}}`), behindCode)
		require.NoError(t, err)
		assert.Empty(t, clearedReport, "explicit null overriding non-nil pointer produces no finding")
	})

	t.Run("non-omittable nil struct pointer compares whole while omittable pointers walk by member", func(t *testing.T) {
		t.Parallel()
		var zeroOuter nonOmittableNullOuter
		populated := nonOmittableNullOuter{Inner: nonOmittableNullInner{
			Nested:         &nestedCount{Count: 1},
			OmittableZero:  &nestedCount{Count: 2},
			OmittableEmpty: &nestedCount{Count: 3},
			Raw:            jsontext.Value(`{"k":1}`),
			Dynamic:        map[string]int{"k": 1},
			Entries:        map[string]int{"a": 4},
		}}
		wantForward := []ir.Diagnostic{
			line("/inner/dynamic", `the default "null"`, `the default "{\"k\":1}"`),
			line("/inner/entries/a", none, `the default "4"`),
			line("/inner/nested", `the default "null"`, `the default "{\"count\":1}"`),
			line("/inner/omittableEmpty/count", none, `the default "3"`),
			line("/inner/omittableZero/count", none, `the default "2"`),
			line("/inner/raw", `the default "null"`, `the default "{\"k\":1}"`),
		}
		wantReverse := []ir.Diagnostic{
			line("/inner/dynamic", `the default "{\"k\":1}"`, `the default "null"`),
			line("/inner/entries/a", `the default "4"`, none),
			line("/inner/nested", `the default "{\"count\":1}"`, `the default "null"`),
			line("/inner/omittableEmpty/count", `the default "3"`, none),
			line("/inner/omittableZero/count", `the default "2"`, none),
			line("/inner/raw", `the default "{\"k\":1}"`, `the default "null"`),
		}
		assert.Empty(t, cmp.Diff(wantForward, reportBetweenValues(t, zeroOuter, populated)), "forward (-want +got)")
		assert.Empty(t, cmp.Diff(wantReverse, reportBetweenValues(t, populated, zeroOuter)), "reverse (-want +got)")

		nonOmittedBase := nonOmittableNullOuter{Inner: nonOmittableNullInner{Active: 1}}
		nonOmittedSet := nonOmittableNullOuter{Inner: nonOmittableNullInner{
			Active:         1,
			Nested:         &nestedCount{Count: 1},
			OmittableZero:  &nestedCount{Count: 2},
			OmittableEmpty: &nestedCount{Count: 3},
			Raw:            jsontext.Value(`{"k":1}`),
			Dynamic:        map[string]int{"k": 1},
			Entries:        map[string]int{"a": 4},
		}}
		assert.Empty(t, cmp.Diff(wantForward, reportBetweenValues(t, nonOmittedBase, nonOmittedSet)),
			"omitted struct matches non-omitted sibling (-want +got)")
	})

	t.Run("omitted primitive compares whole against non-empty object", func(t *testing.T) {
		t.Parallel()
		var first omittedPrimitiveHolder
		second := objectFieldHolder{Value: nestedCount{Count: 1}}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/value", `the default "0"`, `the default "{\"count\":1}"`)},
			reportBetweenValues(t, first, second)), "forward (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/value", `the default "{\"count\":1}"`, `the default "0"`)},
			reportBetweenValues(t, second, first)), "reverse (-want +got)")
	})

	t.Run("omitted omitempty map walks by member against non-empty map", func(t *testing.T) {
		t.Parallel()
		var first omittedMapHolder
		second := omittedMapHolder{Entries: map[string]int{"a": 1}}
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/entries/a", none, `the default "1"`)},
			reportBetweenValues(t, first, second)), "forward (-want +got)")
		assert.Empty(t, cmp.Diff([]ir.Diagnostic{line("/entries/a", `the default "1"`, none)},
			reportBetweenValues(t, second, first)), "reverse (-want +got)")
	})
}

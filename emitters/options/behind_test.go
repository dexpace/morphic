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
	Set bool
	X   int
}

// MarshalJSONTo writes null at the zero and an object otherwise.
func (value nullAtZero) MarshalJSONTo(encoder *jsontext.Encoder) error {
	if !value.Set {
		return encoder.WriteToken(jsontext.Null)
	}
	return encoder.WriteValue(fmt.Appendf(nil, `{"x":%d}`, value.X))
}

// UnmarshalJSONFrom reads what MarshalJSONTo writes.
func (value *nullAtZero) UnmarshalJSONFrom(decoder *jsontext.Decoder) error {
	var read *struct {
		X int `json:"x"`
	}
	if err := json.UnmarshalDecode(decoder, &read); err != nil || read == nil {
		return err
	}
	value.Set, value.X = true, read.X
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

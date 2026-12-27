// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package manifest_test

import (
	"encoding/json/v2"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/manifest"
)

func validJournal() manifest.WriteJournal {
	return manifest.WriteJournal{
		SchemaVersion: manifest.SchemaVersion,
		Target:        "go",
		FileDigests: map[string][]string{
			"x.go": {digestAlpha},
		},
	}
}

func TestWriteJournal_RoundTrips(t *testing.T) {
	t.Parallel()
	rows := []struct {
		name      string
		input     manifest.WriteJournal
		want      manifest.WriteJournal
		omitEmpty bool
	}{
		{
			name: "sorts digests",
			input: manifest.WriteJournal{
				SchemaVersion: manifest.SchemaVersion,
				Target:        "go",
				FileDigests: map[string][]string{
					"a/x.go": {digestBeta, digestAlpha},
					"x.go":   {digestAlpha},
					"a/404":  {digestBeta},
				},
			},
			want: manifest.WriteJournal{
				SchemaVersion: manifest.SchemaVersion,
				Target:        "go",
				FileDigests: map[string][]string{
					"a/404":  {digestBeta},
					"a/x.go": {digestAlpha, digestBeta},
					"x.go":   {digestAlpha},
				},
			},
		},
		{
			name: "admits a name beginning with a reserved one and one below the root",
			input: manifest.WriteJournal{
				SchemaVersion: manifest.SchemaVersion,
				Target:        "go",
				FileDigests: map[string][]string{
					manifest.FileName + ".bak": {digestAlpha},
					"sub/" + manifest.FileName: {digestBeta},
				},
			},
			want: manifest.WriteJournal{
				SchemaVersion: manifest.SchemaVersion,
				Target:        "go",
				FileDigests: map[string][]string{
					manifest.FileName + ".bak": {digestAlpha},
					"sub/" + manifest.FileName: {digestBeta},
				},
			},
		},
		{
			name: "admits a known path longer than a segment the engine writes",
			input: manifest.WriteJournal{
				SchemaVersion: manifest.SchemaVersion,
				Target:        "go",
				FileDigests:   map[string][]string{strings.Repeat("\u2c65", 126) + ".kt": {digestAlpha}},
			},
			want: manifest.WriteJournal{
				SchemaVersion: manifest.SchemaVersion,
				Target:        "go",
				FileDigests:   map[string][]string{strings.Repeat("\u2c65", 126) + ".kt": {digestAlpha}},
			},
		},
		{
			name: "omits empty fileDigests",
			input: manifest.WriteJournal{
				SchemaVersion: manifest.SchemaVersion,
				Target:        "go",
				FileDigests:   map[string][]string{},
			},
			want: manifest.WriteJournal{
				SchemaVersion: manifest.SchemaVersion,
				Target:        "go",
			},
			omitEmpty: true,
		},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			raw, err := manifest.EncodeJournal(row.input)
			require.NoError(t, err)
			if row.omitEmpty {
				assert.NotContains(t, string(raw), `"fileDigests"`)
			}
			got, err := manifest.DecodeJournal(raw)
			require.NoError(t, err)
			assert.Empty(t, cmp.Diff(row.want, got), "round-trip mismatch (-want +got)")
		})
	}
}

func TestDecodeJournal_SortsUnorderedEntries(t *testing.T) {
	t.Parallel()
	raw := []byte(`{
  "schemaVersion": 1,
  "target": "go",
  "fileDigests": {
    "x.go": ["` + digestBeta + `", "` + digestAlpha + `"],
    "a.go": ["` + digestAlpha + `"]
  }
}`)
	got, err := manifest.DecodeJournal(raw)
	require.NoError(t, err)
	want := manifest.WriteJournal{
		SchemaVersion: manifest.SchemaVersion,
		Target:        "go",
		FileDigests: map[string][]string{
			"a.go": {digestAlpha},
			"x.go": {digestAlpha, digestBeta},
		},
	}
	assert.Empty(t, cmp.Diff(want, got), "decoded write journal mismatch (-want +got)")
}

func TestEncodeJournal_WritesTheCanonicalForm(t *testing.T) {
	t.Parallel()
	valid := manifest.WriteJournal{
		SchemaVersion: manifest.SchemaVersion,
		Target:        "go",
		FileDigests: map[string][]string{
			"z.go":        {digestBeta, digestAlpha},
			"a.go":        {digestAlpha},
			escapablePath: {digestBeta},
		},
	}
	want := `{
  "schemaVersion": 1,
  "target": "go",
  "fileDigests": {
    "` + escapablePath + `": [
      "` + digestBeta + `"
    ],
    "a.go": [
      "` + digestAlpha + `"
    ],
    "z.go": [
      "` + digestAlpha + `",
      "` + digestBeta + `"
    ]
  }
}
`
	// Each encoding walks the map afresh, so one in a fixed order could match
	// by chance; enough of them cannot.
	const encodings = 32
	for range encodings {
		got, err := manifest.EncodeJournal(valid)
		require.NoError(t, err)
		require.Equal(t, want, string(got))
	}
}

func TestEncodeJournal_LeavesItsArgumentAsItWas(t *testing.T) {
	t.Parallel()
	valid := manifest.WriteJournal{
		SchemaVersion: manifest.SchemaVersion,
		Target:        "go",
		FileDigests: map[string][]string{
			"x.go": {digestBeta, digestAlpha},
		},
	}
	_, err := manifest.EncodeJournal(valid)
	require.NoError(t, err)
	assert.Equal(t, []string{digestBeta, digestAlpha}, valid.FileDigests["x.go"])
}

func TestDecodeJournal_Refuses(t *testing.T) {
	t.Parallel()
	marshalRaw := func(t *testing.T, value any) []byte {
		t.Helper()
		raw, err := json.Marshal(value)
		require.NoError(t, err)
		return raw
	}
	withChange := func(t *testing.T, mutate func(*manifest.WriteJournal)) []byte {
		t.Helper()
		value := validJournal()
		mutate(&value)
		return marshalRaw(t, value)
	}

	type journalDecodeRow struct {
		name         string
		raw          []byte
		wantNewer    bool
		wantContains string
	}

	baseRows := []journalDecodeRow{
		{name: "not json", raw: []byte("not json")},
		{name: "null", raw: []byte("null"), wantContains: "schemaVersion is missing"},
		{name: "empty object", raw: []byte("{}"), wantContains: "schemaVersion is missing"},
		{name: "null schemaVersion", raw: []byte(`{"schemaVersion":null,"target":"go"}`), wantContains: "schemaVersion is missing"},
		{name: "schemaVersion 0", raw: withChange(t, func(value *manifest.WriteJournal) { value.SchemaVersion = 0 })},
		{name: "schemaVersion -1", raw: withChange(t, func(value *manifest.WriteJournal) { value.SchemaVersion = -1 })},
		{name: "schemaVersion string", raw: []byte(`{"schemaVersion":"1","target":"go"}`),
			wantContains: `decode write journal: "/schemaVersion": want an integer, got a string`},
		{name: "schemaVersion 2 with unknown member", raw: []byte(`{"schemaVersion":2,"target":"go","entities":{}}`), wantNewer: true},
		{name: "schemaVersion 1 with unknown member", raw: []byte(`{"schemaVersion":1,"target":"go","entities":{}}`),
			wantContains: `decode write journal: "/entities": unknown member`},
		{name: "duplicate member name", raw: []byte(`{"schemaVersion":1,"target":"go","target":"go"}`)},
		{name: "invalid UTF-8 in target", raw: []byte("{\"schemaVersion\":1,\"target\":\"go\xff\"}")},
		{name: "empty target", raw: withChange(t, func(value *manifest.WriteJournal) { value.Target = "" })},
		{name: "fileDigests path with empty digest list", raw: []byte(`{"schemaVersion":1,"target":"go","fileDigests":{"a":[]}}`)},
		{name: "fileDigests path with null digest list", raw: []byte(`{"schemaVersion":1,"target":"go","fileDigests":{"a":null}}`)},
		{name: "duplicate digest at path", raw: withChange(t, func(value *manifest.WriteJournal) {
			value.FileDigests["x.go"] = []string{digestAlpha, digestAlpha}
		})},
		{name: "reserved manifest file in fileDigests", raw: withChange(t, func(value *manifest.WriteJournal) {
			value.FileDigests[manifest.FileName] = []string{digestAlpha}
		})},
		{name: "under reserved pending manifest in fileDigests", raw: withChange(t, func(value *manifest.WriteJournal) {
			value.FileDigests[manifest.PendingName+"/x"] = []string{digestAlpha}
		})},
		{name: "reserved pending temporary file in fileDigests", raw: withChange(t, func(value *manifest.WriteJournal) {
			value.FileDigests[manifest.PendingTemporaryName] = []string{digestAlpha}
		})},
	}

	badPaths := slices.Concat(badManifestPaths(), reservedSpellings())
	badDigests := badManifestDigests()
	rows := make([]journalDecodeRow, 0, len(baseRows)+len(badPaths)+len(badDigests))
	rows = append(rows, baseRows...)
	for _, badPath := range badPaths {
		rows = append(rows, journalDecodeRow{
			name: "bad path " + badPath.name,
			raw: withChange(t, func(value *manifest.WriteJournal) {
				value.FileDigests = map[string][]string{badPath.value: {digestAlpha}}
			}),
		})
	}
	for _, badDigest := range badDigests {
		rows = append(rows, journalDecodeRow{
			name: "bad digest " + badDigest.name,
			raw: withChange(t, func(value *manifest.WriteJournal) {
				value.FileDigests["x.go"] = []string{badDigest.value}
			}),
		})
	}

	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			_, err := manifest.DecodeJournal(row.raw)
			require.Error(t, err)
			if row.wantNewer {
				assert.ErrorIs(t, err, manifest.ErrNewerVersion)
			} else {
				assert.NotErrorIs(t, err, manifest.ErrNewerVersion)
			}
			if row.wantContains != "" {
				assert.ErrorContains(t, err, row.wantContains)
			}
		})
	}
}

// TestDecodeJournal_ReportsTheFirstBadPathInByteOrder decodes four bad paths
// many times over, so a walk of them in map order cannot report the first in
// byte order every time by chance.
func TestDecodeJournal_ReportsTheFirstBadPathInByteOrder(t *testing.T) {
	t.Parallel()
	raw := []byte(`{"schemaVersion":1,"target":"go","fileDigests":{` +
		`"z/../y":["` + digestAlpha + `"],` +
		`"m/../n":["` + digestAlpha + `"],` +
		`"a/../b":["` + digestAlpha + `"],` +
		`"d/../e":["` + digestAlpha + `"]}}`)
	const decodings = 32
	for range decodings {
		_, err := manifest.DecodeJournal(raw)
		require.ErrorContains(t, err, `"a/../b"`)
	}
}

// TestEncodeJournal_QuotesWhatItRefusesByItsTail holds each message quoting a
// path to its bounded tail through pathfmt.Quote (while digests are quoted by
// their bounded prefix via %.64q), so an oversized value cannot size the
// message.
func TestEncodeJournal_QuotesWhatItRefusesByItsTail(t *testing.T) {
	t.Parallel()
	rows := []struct {
		name   string
		want   string
		mutate func(*manifest.WriteJournal)
	}{
		{name: "path with no digest", want: "has no digest", mutate: func(value *manifest.WriteJournal) {
			value.FileDigests = map[string][]string{oversized: nil}
		}},
		{name: "path repeating a digest", want: "repeats digest", mutate: func(value *manifest.WriteJournal) {
			value.FileDigests = map[string][]string{oversized: {digestAlpha, digestAlpha}}
		}},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			value := validJournal()
			row.mutate(&value)
			_, err := manifest.EncodeJournal(value)
			require.Error(t, err)
			message := err.Error()
			assert.Less(t, len(message), maxMessageBytes)
			assert.Contains(t, message, row.want)
			assert.Contains(t, message, `"…`)
			assert.Contains(t, message, oversizedTail)
			assert.NotContains(t, message, oversizedHead)
		})
	}
}

func TestEncodeJournal_RefusesWhatDecodeJournalRefuses(t *testing.T) {
	t.Parallel()
	withChange := func(mutate func(*manifest.WriteJournal)) manifest.WriteJournal {
		value := validJournal()
		mutate(&value)
		return value
	}

	type journalEncodeRow struct {
		name  string
		value manifest.WriteJournal
	}

	baseRows := []journalEncodeRow{
		{name: "schemaVersion 0", value: withChange(func(value *manifest.WriteJournal) { value.SchemaVersion = 0 })},
		{name: "schemaVersion -1", value: withChange(func(value *manifest.WriteJournal) { value.SchemaVersion = -1 })},
		{name: "schemaVersion 2", value: withChange(func(value *manifest.WriteJournal) { value.SchemaVersion = 2 })},
		{name: "empty target", value: withChange(func(value *manifest.WriteJournal) { value.Target = "" })},
		{name: "path with no digest", value: withChange(func(value *manifest.WriteJournal) {
			value.FileDigests["x.go"] = nil
		})},
		{name: "duplicate digest at path", value: withChange(func(value *manifest.WriteJournal) {
			value.FileDigests["x.go"] = []string{digestAlpha, digestAlpha}
		})},
		{name: "reserved manifest file in fileDigests", value: withChange(func(value *manifest.WriteJournal) {
			value.FileDigests[manifest.FileName] = []string{digestAlpha}
		})},
		{name: "under reserved pending manifest in fileDigests", value: withChange(func(value *manifest.WriteJournal) {
			value.FileDigests[manifest.PendingName+"/x"] = []string{digestAlpha}
		})},
		{name: "reserved pending temporary file in fileDigests", value: withChange(func(value *manifest.WriteJournal) {
			value.FileDigests[manifest.PendingTemporaryName] = []string{digestAlpha}
		})},
		{name: "invalid UTF-8 in target", value: withChange(func(value *manifest.WriteJournal) {
			value.Target = "go\xff"
		})},
		{name: "invalid UTF-8 in path", value: withChange(func(value *manifest.WriteJournal) {
			value.FileDigests = map[string][]string{"a/\xff": {digestAlpha}}
		})},
	}

	badPaths := slices.Concat(badManifestPaths(), reservedSpellings())
	badDigests := badManifestDigests()
	rows := make([]journalEncodeRow, 0, len(baseRows)+len(badPaths)+len(badDigests))
	rows = append(rows, baseRows...)
	for _, badPath := range badPaths {
		rows = append(rows, journalEncodeRow{
			name: "bad path " + badPath.name,
			value: withChange(func(value *manifest.WriteJournal) {
				value.FileDigests = map[string][]string{badPath.value: {digestAlpha}}
			}),
		})
	}
	for _, badDigest := range badDigests {
		rows = append(rows, journalEncodeRow{
			name: "bad digest " + badDigest.name,
			value: withChange(func(value *manifest.WriteJournal) {
				value.FileDigests["x.go"] = []string{badDigest.value}
			}),
		})
	}

	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			_, err := manifest.EncodeJournal(row.value)
			assert.Error(t, err)
		})
	}
}

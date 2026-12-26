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

func validPending() manifest.Pending {
	return manifest.Pending{
		Schema: manifest.Schema,
		Target: "go",
		Known: map[string][]string{
			"x.go": {digestAlpha},
		},
	}
}

func TestPending_RoundTrips(t *testing.T) {
	t.Parallel()
	rows := []struct {
		name      string
		input     manifest.Pending
		want      manifest.Pending
		omitEmpty bool
	}{
		{
			name: "sorts digests",
			input: manifest.Pending{
				Schema: manifest.Schema,
				Target: "go",
				Known: map[string][]string{
					"a/x.go": {digestBeta, digestAlpha},
					"x.go":   {digestAlpha},
					"a/404":  {digestBeta},
				},
			},
			want: manifest.Pending{
				Schema: manifest.Schema,
				Target: "go",
				Known: map[string][]string{
					"a/404":  {digestBeta},
					"a/x.go": {digestAlpha, digestBeta},
					"x.go":   {digestAlpha},
				},
			},
		},
		{
			name: "admits a name beginning with a reserved one and one below the root",
			input: manifest.Pending{
				Schema: manifest.Schema,
				Target: "go",
				Known: map[string][]string{
					manifest.FileName + ".bak": {digestAlpha},
					"sub/" + manifest.FileName: {digestBeta},
				},
			},
			want: manifest.Pending{
				Schema: manifest.Schema,
				Target: "go",
				Known: map[string][]string{
					manifest.FileName + ".bak": {digestAlpha},
					"sub/" + manifest.FileName: {digestBeta},
				},
			},
		},
		{
			name: "admits a known path longer than a segment the engine writes",
			input: manifest.Pending{
				Schema: manifest.Schema,
				Target: "go",
				Known:  map[string][]string{strings.Repeat("\u2c65", 126) + ".kt": {digestAlpha}},
			},
			want: manifest.Pending{
				Schema: manifest.Schema,
				Target: "go",
				Known:  map[string][]string{strings.Repeat("\u2c65", 126) + ".kt": {digestAlpha}},
			},
		},
		{
			name: "omits empty known",
			input: manifest.Pending{
				Schema: manifest.Schema,
				Target: "go",
				Known:  map[string][]string{},
			},
			want: manifest.Pending{
				Schema: manifest.Schema,
				Target: "go",
			},
			omitEmpty: true,
		},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			raw, err := manifest.EncodePending(row.input)
			require.NoError(t, err)
			if row.omitEmpty {
				assert.NotContains(t, string(raw), `"known"`)
			}
			got, err := manifest.DecodePending(raw)
			require.NoError(t, err)
			assert.Empty(t, cmp.Diff(row.want, got), "round-trip mismatch (-want +got)")
		})
	}
}

func TestDecodePending_SortsUnorderedEntries(t *testing.T) {
	t.Parallel()
	raw := []byte(`{
  "schema": 1,
  "target": "go",
  "known": {
    "x.go": ["` + digestBeta + `", "` + digestAlpha + `"],
    "a.go": ["` + digestAlpha + `"]
  }
}`)
	got, err := manifest.DecodePending(raw)
	require.NoError(t, err)
	want := manifest.Pending{
		Schema: manifest.Schema,
		Target: "go",
		Known: map[string][]string{
			"a.go": {digestAlpha},
			"x.go": {digestAlpha, digestBeta},
		},
	}
	assert.Empty(t, cmp.Diff(want, got), "decoded pending manifest mismatch (-want +got)")
}

func TestEncodePending_WritesTheCanonicalForm(t *testing.T) {
	t.Parallel()
	valid := manifest.Pending{
		Schema: manifest.Schema,
		Target: "go",
		Known: map[string][]string{
			"z.go":        {digestBeta, digestAlpha},
			"a.go":        {digestAlpha},
			escapablePath: {digestBeta},
		},
	}
	want := `{
  "schema": 1,
  "target": "go",
  "known": {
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
		got, err := manifest.EncodePending(valid)
		require.NoError(t, err)
		require.Equal(t, want, string(got))
	}
}

func TestEncodePending_LeavesItsArgumentAsItWas(t *testing.T) {
	t.Parallel()
	valid := manifest.Pending{
		Schema: manifest.Schema,
		Target: "go",
		Known: map[string][]string{
			"x.go": {digestBeta, digestAlpha},
		},
	}
	_, err := manifest.EncodePending(valid)
	require.NoError(t, err)
	assert.Equal(t, []string{digestBeta, digestAlpha}, valid.Known["x.go"])
}

func TestDecodePending_Refuses(t *testing.T) {
	t.Parallel()
	marshalRaw := func(t *testing.T, value any) []byte {
		t.Helper()
		raw, err := json.Marshal(value)
		require.NoError(t, err)
		return raw
	}
	withChange := func(t *testing.T, mutate func(*manifest.Pending)) []byte {
		t.Helper()
		value := validPending()
		mutate(&value)
		return marshalRaw(t, value)
	}

	type pendingDecodeRow struct {
		name         string
		raw          []byte
		wantNewer    bool
		wantContains string
	}

	baseRows := []pendingDecodeRow{
		{name: "not json", raw: []byte("not json")},
		{name: "null", raw: []byte("null"), wantContains: "schema is missing"},
		{name: "empty object", raw: []byte("{}"), wantContains: "schema is missing"},
		{name: "null schema", raw: []byte(`{"schema":null,"target":"go"}`), wantContains: "schema is missing"},
		{name: "schema 0", raw: withChange(t, func(value *manifest.Pending) { value.Schema = 0 })},
		{name: "schema -1", raw: withChange(t, func(value *manifest.Pending) { value.Schema = -1 })},
		{name: "schema string", raw: []byte(`{"schema":"1","target":"go"}`),
			wantContains: `decode pending manifest: "/schema": want an integer, got a string`},
		{name: "schema 2 with unknown member", raw: []byte(`{"schema":2,"target":"go","entities":{}}`), wantNewer: true},
		{name: "schema 1 with unknown member", raw: []byte(`{"schema":1,"target":"go","entities":{}}`),
			wantContains: `decode pending manifest: "/entities": unknown member`},
		{name: "duplicate member name", raw: []byte(`{"schema":1,"target":"go","target":"go"}`)},
		{name: "invalid UTF-8 in target", raw: []byte("{\"schema\":1,\"target\":\"go\xff\"}")},
		{name: "empty target", raw: withChange(t, func(value *manifest.Pending) { value.Target = "" })},
		{name: "known path with empty digest list", raw: []byte(`{"schema":1,"target":"go","known":{"a":[]}}`)},
		{name: "known path with null digest list", raw: []byte(`{"schema":1,"target":"go","known":{"a":null}}`)},
		{name: "duplicate digest at known path", raw: withChange(t, func(value *manifest.Pending) {
			value.Known["x.go"] = []string{digestAlpha, digestAlpha}
		})},
		{name: "reserved manifest file in known", raw: withChange(t, func(value *manifest.Pending) {
			value.Known[manifest.FileName] = []string{digestAlpha}
		})},
		{name: "under reserved pending manifest in known", raw: withChange(t, func(value *manifest.Pending) {
			value.Known[manifest.PendingName+"/x"] = []string{digestAlpha}
		})},
		{name: "reserved pending temporary file in known", raw: withChange(t, func(value *manifest.Pending) {
			value.Known[manifest.PendingTemporaryName] = []string{digestAlpha}
		})},
	}

	badPaths := slices.Concat(badManifestPaths(), reservedSpellings())
	badDigests := badManifestDigests()
	rows := make([]pendingDecodeRow, 0, len(baseRows)+len(badPaths)+len(badDigests))
	rows = append(rows, baseRows...)
	for _, badPath := range badPaths {
		rows = append(rows, pendingDecodeRow{
			name: "bad known path " + badPath.name,
			raw: withChange(t, func(value *manifest.Pending) {
				value.Known = map[string][]string{badPath.value: {digestAlpha}}
			}),
		})
	}
	for _, badDigest := range badDigests {
		rows = append(rows, pendingDecodeRow{
			name: "bad digest " + badDigest.name,
			raw: withChange(t, func(value *manifest.Pending) {
				value.Known["x.go"] = []string{badDigest.value}
			}),
		})
	}

	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			_, err := manifest.DecodePending(row.raw)
			require.Error(t, err)
			if row.wantNewer {
				assert.ErrorIs(t, err, manifest.ErrNewerSchema)
			} else {
				assert.NotErrorIs(t, err, manifest.ErrNewerSchema)
			}
			if row.wantContains != "" {
				assert.ErrorContains(t, err, row.wantContains)
			}
		})
	}
}

// TestDecodePending_ReportsTheFirstBadKnownPathInByteOrder decodes four bad
// known paths many times over, so a walk of them in map order cannot report
// the first in byte order every time by chance.
func TestDecodePending_ReportsTheFirstBadKnownPathInByteOrder(t *testing.T) {
	t.Parallel()
	raw := []byte(`{"schema":1,"target":"go","known":{` +
		`"z/../y":["` + digestAlpha + `"],` +
		`"m/../n":["` + digestAlpha + `"],` +
		`"a/../b":["` + digestAlpha + `"],` +
		`"d/../e":["` + digestAlpha + `"]}}`)
	const decodings = 32
	for range decodings {
		_, err := manifest.DecodePending(raw)
		require.ErrorContains(t, err, `"a/../b"`)
	}
}

// TestEncodePending_QuotesWhatItRefusesByItsTail holds each message quoting a
// known path to its bounded tail through pathquote.Quote (while digests are
// quoted by their bounded prefix via %.64q), so an oversized value cannot size
// the message.
func TestEncodePending_QuotesWhatItRefusesByItsTail(t *testing.T) {
	t.Parallel()
	rows := []struct {
		name   string
		want   string
		mutate func(*manifest.Pending)
	}{
		{name: "known path with no digest", want: "has no digest", mutate: func(value *manifest.Pending) {
			value.Known = map[string][]string{oversized: nil}
		}},
		{name: "known path repeating a digest", want: "repeats digest", mutate: func(value *manifest.Pending) {
			value.Known = map[string][]string{oversized: {digestAlpha, digestAlpha}}
		}},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			value := validPending()
			row.mutate(&value)
			_, err := manifest.EncodePending(value)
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

func TestEncodePending_RefusesWhatDecodePendingRefuses(t *testing.T) {
	t.Parallel()
	withChange := func(mutate func(*manifest.Pending)) manifest.Pending {
		value := validPending()
		mutate(&value)
		return value
	}

	type pendingEncodeRow struct {
		name  string
		value manifest.Pending
	}

	baseRows := []pendingEncodeRow{
		{name: "schema 0", value: withChange(func(value *manifest.Pending) { value.Schema = 0 })},
		{name: "schema -1", value: withChange(func(value *manifest.Pending) { value.Schema = -1 })},
		{name: "schema 2", value: withChange(func(value *manifest.Pending) { value.Schema = 2 })},
		{name: "empty target", value: withChange(func(value *manifest.Pending) { value.Target = "" })},
		{name: "known path with no digest", value: withChange(func(value *manifest.Pending) {
			value.Known["x.go"] = nil
		})},
		{name: "duplicate digest at known path", value: withChange(func(value *manifest.Pending) {
			value.Known["x.go"] = []string{digestAlpha, digestAlpha}
		})},
		{name: "reserved manifest file in known", value: withChange(func(value *manifest.Pending) {
			value.Known[manifest.FileName] = []string{digestAlpha}
		})},
		{name: "under reserved pending manifest in known", value: withChange(func(value *manifest.Pending) {
			value.Known[manifest.PendingName+"/x"] = []string{digestAlpha}
		})},
		{name: "reserved pending temporary file in known", value: withChange(func(value *manifest.Pending) {
			value.Known[manifest.PendingTemporaryName] = []string{digestAlpha}
		})},
		{name: "invalid UTF-8 in target", value: withChange(func(value *manifest.Pending) {
			value.Target = "go\xff"
		})},
		{name: "invalid UTF-8 in known path", value: withChange(func(value *manifest.Pending) {
			value.Known = map[string][]string{"a/\xff": {digestAlpha}}
		})},
	}

	badPaths := slices.Concat(badManifestPaths(), reservedSpellings())
	badDigests := badManifestDigests()
	rows := make([]pendingEncodeRow, 0, len(baseRows)+len(badPaths)+len(badDigests))
	rows = append(rows, baseRows...)
	for _, badPath := range badPaths {
		rows = append(rows, pendingEncodeRow{
			name: "bad known path " + badPath.name,
			value: withChange(func(value *manifest.Pending) {
				value.Known = map[string][]string{badPath.value: {digestAlpha}}
			}),
		})
	}
	for _, badDigest := range badDigests {
		rows = append(rows, pendingEncodeRow{
			name: "bad digest " + badDigest.name,
			value: withChange(func(value *manifest.Pending) {
				value.Known["x.go"] = []string{badDigest.value}
			}),
		})
	}

	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			_, err := manifest.EncodePending(row.value)
			assert.Error(t, err)
		})
	}
}

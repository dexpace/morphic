// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package manifest_test

import (
	"encoding/json/v2"
	"math"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/pathfold"
)

const (
	digestAlpha = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	digestBeta  = "sha256:fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	// escapablePath holds what an HTML- or JavaScript-safe encoder would escape,
	// so a canonical form written raw pins that no such escaping is applied.
	escapablePath = "a&b<c>\u2028\u00e9.go"
)

func validManifest() manifest.Manifest {
	return manifest.Manifest{
		SchemaVersion:  manifest.SchemaVersion,
		Target:         "go",
		OptionsVersion: 1,
		Inputs: manifest.Inputs{
			DocumentDigest: "sha256:doc",
			PlanDigest:     "sha256:plan",
			MorphicBuild:   "morphic@dev go1.27.4",
			ConfigDigest:   "sha256:config",
		},
		Files: []manifest.File{
			{Path: "client.go", Digest: digestAlpha},
			{Path: "models/user.go", Digest: digestBeta},
		},
	}
}

func TestManifest_RoundTrips(t *testing.T) {
	t.Parallel()
	rows := []struct {
		name      string
		input     manifest.Manifest
		want      manifest.Manifest
		omitFiles bool
	}{
		{
			name: "sorts files by path",
			input: manifest.Manifest{
				SchemaVersion:  manifest.SchemaVersion,
				Target:         "go",
				OptionsVersion: 1,
				Inputs:         validManifest().Inputs,
				Files: []manifest.File{
					{Path: "models/user.go", Digest: digestBeta},
					{Path: "client.go", Digest: digestAlpha},
				},
			},
			want: validManifest(),
		},
		{
			name: "admits hidden, leading double dot, spaces and non-ASCII paths",
			input: manifest.Manifest{
				SchemaVersion:  manifest.SchemaVersion,
				Target:         "go",
				OptionsVersion: 1,
				Inputs:         validManifest().Inputs,
				Files: []manifest.File{
					{Path: "\u00e9/x", Digest: digestAlpha},
					{Path: "a b/c", Digest: digestBeta},
					{Path: "..a", Digest: digestAlpha},
					{Path: ".hidden", Digest: digestBeta},
				},
			},
			want: manifest.Manifest{
				SchemaVersion:  manifest.SchemaVersion,
				Target:         "go",
				OptionsVersion: 1,
				Inputs:         validManifest().Inputs,
				Files: []manifest.File{
					{Path: "..a", Digest: digestAlpha},
					{Path: ".hidden", Digest: digestBeta},
					{Path: "a b/c", Digest: digestBeta},
					{Path: "\u00e9/x", Digest: digestAlpha},
				},
			},
		},
		{
			name: "admits a reserved name below the root",
			input: manifest.Manifest{
				SchemaVersion:  manifest.SchemaVersion,
				Target:         "go",
				OptionsVersion: 1,
				Inputs:         validManifest().Inputs,
				Files: []manifest.File{
					{Path: "docs/" + manifest.PendingTemporaryName, Digest: digestAlpha},
					{Path: "docs/" + manifest.FileName, Digest: digestAlpha},
					{Path: "docs/" + manifest.PendingName, Digest: digestBeta},
				},
			},
			want: manifest.Manifest{
				SchemaVersion:  manifest.SchemaVersion,
				Target:         "go",
				OptionsVersion: 1,
				Inputs:         validManifest().Inputs,
				Files: []manifest.File{
					{Path: "docs/" + manifest.PendingTemporaryName, Digest: digestAlpha},
					{Path: "docs/" + manifest.FileName, Digest: digestAlpha},
					{Path: "docs/" + manifest.PendingName, Digest: digestBeta},
				},
			},
		},
		{
			name: "admits a name beginning with a reserved one and one below the root",
			input: manifest.Manifest{
				SchemaVersion:  manifest.SchemaVersion,
				Target:         "go",
				OptionsVersion: 1,
				Inputs:         validManifest().Inputs,
				Files: []manifest.File{
					{Path: "sub/" + manifest.FileName, Digest: digestBeta},
					{Path: manifest.FileName + ".bak", Digest: digestAlpha},
				},
			},
			want: manifest.Manifest{
				SchemaVersion:  manifest.SchemaVersion,
				Target:         "go",
				OptionsVersion: 1,
				Inputs:         validManifest().Inputs,
				Files: []manifest.File{
					{Path: manifest.FileName + ".bak", Digest: digestAlpha},
					{Path: "sub/" + manifest.FileName, Digest: digestBeta},
				},
			},
		},
		{
			name: "omits empty files and decodes to nil",
			input: manifest.Manifest{
				SchemaVersion:  manifest.SchemaVersion,
				Target:         "go",
				OptionsVersion: 1,
				Inputs:         validManifest().Inputs,
				Files:          []manifest.File{},
			},
			want: manifest.Manifest{
				SchemaVersion:  manifest.SchemaVersion,
				Target:         "go",
				OptionsVersion: 1,
				Inputs:         validManifest().Inputs,
				Files:          nil,
			},
			omitFiles: true,
		},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			raw, err := manifest.Encode(row.input)
			require.NoError(t, err)
			if row.omitFiles {
				assert.NotContains(t, string(raw), `"files"`)
			}
			got, err := manifest.Decode(raw)
			require.NoError(t, err)
			assert.Empty(t, cmp.Diff(row.want, got), "round-trip mismatch (-want +got)")
		})
	}
}

func TestDecode_SortsUnorderedFiles(t *testing.T) {
	t.Parallel()
	raw := []byte(`{
  "schemaVersion": 1,
  "target": "go",
  "optionsVersion": 1,
  "inputs": {
    "documentDigest": "sha256:doc",
    "planDigest": "sha256:plan",
    "morphicBuild": "morphic@dev go1.27.4",
    "configDigest": "sha256:config"
  },
  "files": [
    {"path": "models/user.go", "digest": "` + digestBeta + `"},
    {"path": "client.go", "digest": "` + digestAlpha + `"}
  ]
}`)
	got, err := manifest.Decode(raw)
	require.NoError(t, err)
	assert.Empty(t, cmp.Diff(validManifest(), got), "decoded manifest mismatch (-want +got)")
}

func TestEncode_WritesTheCanonicalForm(t *testing.T) {
	t.Parallel()
	valid := validManifest()
	valid.Files = append(valid.Files, manifest.File{Path: escapablePath, Digest: digestBeta})
	first, err := manifest.Encode(valid)
	require.NoError(t, err)
	second, err := manifest.Encode(valid)
	require.NoError(t, err)
	assert.Equal(t, first, second)

	want := `{
  "schemaVersion": 1,
  "target": "go",
  "optionsVersion": 1,
  "inputs": {
    "documentDigest": "sha256:doc",
    "planDigest": "sha256:plan",
    "morphicBuild": "morphic@dev go1.27.4",
    "configDigest": "sha256:config"
  },
  "files": [
    {
      "path": "` + escapablePath + `",
      "digest": "` + digestBeta + `"
    },
    {
      "path": "client.go",
      "digest": "` + digestAlpha + `"
    },
    {
      "path": "models/user.go",
      "digest": "` + digestBeta + `"
    }
  ]
}
`
	assert.Equal(t, want, string(first))
}

func TestEncode_LeavesItsArgumentAsItWas(t *testing.T) {
	t.Parallel()
	valid := validManifest()
	valid.Files = []manifest.File{
		{Path: "z.go", Digest: digestBeta},
		{Path: "a.go", Digest: digestAlpha},
	}
	_, err := manifest.Encode(valid)
	require.NoError(t, err)
	assert.Equal(t, []manifest.File{
		{Path: "z.go", Digest: digestBeta},
		{Path: "a.go", Digest: digestAlpha},
	}, valid.Files)
}

func TestDecode_Refuses(t *testing.T) {
	t.Parallel()
	marshalRaw := func(t *testing.T, value any) []byte {
		t.Helper()
		raw, err := json.Marshal(value)
		require.NoError(t, err)
		return raw
	}
	withChange := func(t *testing.T, mutate func(*manifest.Manifest)) []byte {
		t.Helper()
		value := validManifest()
		mutate(&value)
		return marshalRaw(t, value)
	}

	type decodeRow struct {
		name         string
		raw          []byte
		wantNewer    bool
		wantContains string
	}

	baseRows := []decodeRow{
		{name: "not json", raw: []byte("not json")},
		{name: "null", raw: []byte("null"), wantContains: "schemaVersion is missing"},
		{name: "empty object", raw: []byte("{}"), wantContains: "schemaVersion is missing"},
		{name: "null schemaVersion", raw: []byte(`{"schemaVersion":null,"target":"go","optionsVersion":1,"inputs":{"documentDigest":"d","planDigest":"p","morphicBuild":"e","configDigest":"c"}}`), wantContains: "schemaVersion is missing"},
		{name: "schemaVersion 0", raw: withChange(t, func(value *manifest.Manifest) { value.SchemaVersion = 0 })},
		{name: "schemaVersion -1", raw: withChange(t, func(value *manifest.Manifest) { value.SchemaVersion = -1 })},
		{name: "schemaVersion string", raw: []byte(`{"schemaVersion":"1","target":"go","optionsVersion":1,"inputs":{"documentDigest":"d","planDigest":"p","morphicBuild":"e","configDigest":"c"}}`),
			wantContains: `decode manifest: "/schemaVersion": want an integer, got a string`},
		{name: "schemaVersion 2 with unknown member", raw: []byte(`{"schemaVersion":2,"target":"go","optionsVersion":1,"inputs":{"documentDigest":"d","planDigest":"p","morphicBuild":"e","configDigest":"c"},"entities":{}}`), wantNewer: true},
		{name: "schemaVersion 1 with unknown member", raw: []byte(`{"schemaVersion":1,"target":"go","optionsVersion":1,"inputs":{"documentDigest":"d","planDigest":"p","morphicBuild":"e","configDigest":"c"},"entities":{}}`),
			wantContains: `decode manifest: "/entities": unknown member`},
		{name: "file with unknown member", raw: []byte(`{"schemaVersion":1,"target":"go","optionsVersion":1,"inputs":{"documentDigest":"d","planDigest":"p","morphicBuild":"e","configDigest":"c"},"files":[{"path":"a.go","digest":"` + digestAlpha + `","origins":["x"]}]}`)},
		{name: "duplicate member name", raw: []byte(`{"schemaVersion":1,"target":"go","target":"go","optionsVersion":1,"inputs":{"documentDigest":"d","planDigest":"p","morphicBuild":"e","configDigest":"c"}}`)},
		{name: "invalid UTF-8 in target", raw: []byte("{\"schemaVersion\":1,\"target\":\"go\xff\",\"optionsVersion\":1,\"inputs\":{\"documentDigest\":\"d\",\"planDigest\":\"p\",\"morphicBuild\":\"e\",\"configDigest\":\"c\"}}")},
		{name: "invalid UTF-8 in file path", raw: []byte("{\"schemaVersion\":1,\"target\":\"go\",\"optionsVersion\":1,\"inputs\":{\"documentDigest\":\"d\",\"planDigest\":\"p\",\"morphicBuild\":\"e\",\"configDigest\":\"c\"},\"files\":[{\"path\":\"a/\xff\",\"digest\":\"" + digestAlpha + "\"}]}")},
		{name: "empty target", raw: withChange(t, func(value *manifest.Manifest) { value.Target = "" })},
		{name: "optionsVersion 0", raw: withChange(t, func(value *manifest.Manifest) { value.OptionsVersion = 0 })},
		{name: "optionsVersion -1", raw: withChange(t, func(value *manifest.Manifest) { value.OptionsVersion = -1 })},
		{name: "empty inputs.documentDigest", raw: withChange(t, func(value *manifest.Manifest) { value.Inputs.DocumentDigest = "" })},
		{name: "empty inputs.planDigest", raw: withChange(t, func(value *manifest.Manifest) { value.Inputs.PlanDigest = "" })},
		{name: "empty inputs.morphicBuild", raw: withChange(t, func(value *manifest.Manifest) { value.Inputs.MorphicBuild = "" })},
		{name: "empty inputs.configDigest", raw: withChange(t, func(value *manifest.Manifest) { value.Inputs.ConfigDigest = "" })},
		{name: "missing inputs member", raw: []byte(`{"schemaVersion":1,"target":"go","optionsVersion":1}`)},
		{name: "duplicate file path", raw: withChange(t, func(value *manifest.Manifest) {
			value.Files = []manifest.File{
				{Path: "client.go", Digest: digestAlpha},
				{Path: "client.go", Digest: digestBeta},
			}
		})},
		{name: "reserved manifest file", raw: withChange(t, func(value *manifest.Manifest) {
			value.Files[0].Path = manifest.FileName
		})},
		{name: "under reserved pending manifest", raw: withChange(t, func(value *manifest.Manifest) {
			value.Files[0].Path = manifest.PendingName + "/x"
		})},
		{name: "reserved pending temporary file", raw: withChange(t, func(value *manifest.Manifest) {
			value.Files[0].Path = manifest.PendingTemporaryName
		})},
	}

	badPaths := slices.Concat(badManifestPaths(), reservedSpellings())
	badDigests := badManifestDigests()
	rows := make([]decodeRow, 0, len(baseRows)+len(badPaths)+len(badDigests))
	rows = append(rows, baseRows...)
	for _, badPath := range badPaths {
		rows = append(rows, decodeRow{
			name: "bad path " + badPath.name,
			raw: withChange(t, func(value *manifest.Manifest) {
				value.Files[0].Path = badPath.value
			}),
		})
	}
	for _, badDigest := range badDigests {
		rows = append(rows, decodeRow{
			name: "bad digest " + badDigest.name,
			raw: withChange(t, func(value *manifest.Manifest) {
				value.Files[0].Digest = badDigest.value
			}),
		})
	}

	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			_, err := manifest.Decode(row.raw)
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

func TestEncode_RefusesWhatDecodeRefuses(t *testing.T) {
	t.Parallel()
	withChange := func(mutate func(*manifest.Manifest)) manifest.Manifest {
		value := validManifest()
		mutate(&value)
		return value
	}

	type encodeRow struct {
		name  string
		value manifest.Manifest
	}

	baseRows := []encodeRow{
		{name: "schemaVersion 0", value: withChange(func(value *manifest.Manifest) { value.SchemaVersion = 0 })},
		{name: "schemaVersion -1", value: withChange(func(value *manifest.Manifest) { value.SchemaVersion = -1 })},
		{name: "schemaVersion 2", value: withChange(func(value *manifest.Manifest) { value.SchemaVersion = 2 })},
		{name: "empty target", value: withChange(func(value *manifest.Manifest) { value.Target = "" })},
		{name: "optionsVersion 0", value: withChange(func(value *manifest.Manifest) { value.OptionsVersion = 0 })},
		{name: "optionsVersion -1", value: withChange(func(value *manifest.Manifest) { value.OptionsVersion = -1 })},
		{name: "empty inputs.documentDigest", value: withChange(func(value *manifest.Manifest) { value.Inputs.DocumentDigest = "" })},
		{name: "empty inputs.planDigest", value: withChange(func(value *manifest.Manifest) { value.Inputs.PlanDigest = "" })},
		{name: "empty inputs.morphicBuild", value: withChange(func(value *manifest.Manifest) { value.Inputs.MorphicBuild = "" })},
		{name: "empty inputs.configDigest", value: withChange(func(value *manifest.Manifest) { value.Inputs.ConfigDigest = "" })},
		{name: "duplicate file path", value: withChange(func(value *manifest.Manifest) {
			value.Files = []manifest.File{
				{Path: "client.go", Digest: digestAlpha},
				{Path: "client.go", Digest: digestBeta},
			}
		})},
		{name: "reserved manifest file", value: withChange(func(value *manifest.Manifest) {
			value.Files[0].Path = manifest.FileName
		})},
		{name: "under reserved pending manifest", value: withChange(func(value *manifest.Manifest) {
			value.Files[0].Path = manifest.PendingName + "/x"
		})},
		{name: "reserved pending temporary file", value: withChange(func(value *manifest.Manifest) {
			value.Files[0].Path = manifest.PendingTemporaryName
		})},
		{name: "invalid UTF-8 in target", value: withChange(func(value *manifest.Manifest) {
			value.Target = "go\xff"
		})},
		{name: "invalid UTF-8 in file path", value: withChange(func(value *manifest.Manifest) {
			value.Files[0].Path = "a/\xff"
		})},
	}

	badPaths := slices.Concat(badManifestPaths(), reservedSpellings())
	badDigests := badManifestDigests()
	rows := make([]encodeRow, 0, len(baseRows)+len(badPaths)+len(badDigests))
	rows = append(rows, baseRows...)
	for _, badPath := range badPaths {
		rows = append(rows, encodeRow{
			name: "bad path " + badPath.name,
			value: withChange(func(value *manifest.Manifest) {
				value.Files[0].Path = badPath.value
			}),
		})
	}
	for _, badDigest := range badDigests {
		rows = append(rows, encodeRow{
			name: "bad digest " + badDigest.name,
			value: withChange(func(value *manifest.Manifest) {
				value.Files[0].Digest = badDigest.value
			}),
		})
	}

	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			_, err := manifest.Encode(row.value)
			assert.Error(t, err)
		})
	}
}

// maxMessageBytes bounds a message quoting an oversized string: each quotes at
// most 64 characters of it.
const maxMessageBytes = 256

// oversizedHead and oversizedTail mark the ends of oversized, so a message
// quoting its tail keeps oversizedTail and drops oversizedHead, and one
// quoting its prefix keeps oversizedHead and drops oversizedTail.
const (
	oversizedHead = "head-marker"
	oversizedTail = "tail-marker"
)

// oversized is a string no message may quote whole, with distinct head and
// tail markers.
var oversized = oversizedHead + strings.Repeat("a", 1<<16) + oversizedTail

// TestEncode_QuotesWhatItRefusesWithinBounds holds each message refusing an
// oversized path or digest to a bounded length: paths are quoted by their
// bounded tail through pathfmt.Quote, and digests by their bounded prefix
// (%.64q), so an oversized value cannot size the message.
func TestEncode_QuotesWhatItRefusesWithinBounds(t *testing.T) {
	t.Parallel()
	rows := []struct {
		name   string
		want   string
		prefix bool
		mutate func(*manifest.Manifest)
	}{
		{name: "path holding a backslash", want: "contains a backslash", mutate: func(value *manifest.Manifest) {
			value.Files[0].Path = oversized + `\`
		}},
		{name: "path not clean", want: "is not clean", mutate: func(value *manifest.Manifest) {
			value.Files[0].Path = oversized + "/"
		}},
		{name: "path not local", want: "is absolute", mutate: func(value *manifest.Manifest) {
			value.Files[0].Path = "/" + oversized
		}},
		{name: "path under a reserved name", want: "uses a reserved manifest name", mutate: func(value *manifest.Manifest) {
			value.Files[0].Path = manifest.FileName + "/" + oversized
		}},
		{name: "duplicate path", want: "duplicate path", mutate: func(value *manifest.Manifest) {
			value.Files = []manifest.File{{Path: oversized, Digest: digestAlpha}, {Path: oversized, Digest: digestBeta}}
		}},
		{name: "path with a short digest", want: "has invalid digest", mutate: func(value *manifest.Manifest) {
			value.Files[0] = manifest.File{Path: oversized, Digest: "sha256:"}
		}},
		{name: "path with a digest holding a non-hex letter", want: "has invalid digest", mutate: func(value *manifest.Manifest) {
			value.Files[0] = manifest.File{Path: oversized, Digest: "sha256:" + strings.Repeat("a", 63) + "g"}
		}},
		{name: "long digest", want: "has invalid digest", prefix: true, mutate: func(value *manifest.Manifest) {
			value.Files[0].Digest = "sha256:" + oversized
		}},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			value := validManifest()
			row.mutate(&value)
			_, err := manifest.Encode(value)
			require.Error(t, err)
			message := err.Error()
			assert.Less(t, len(message), maxMessageBytes)
			assert.Contains(t, message, row.want)
			if row.prefix {
				assert.Contains(t, message, `"sha256:`+oversizedHead)
				assert.NotContains(t, message, `"…`)
				assert.NotContains(t, message, oversizedTail)
				return
			}
			assert.Contains(t, message, `"…`)
			assert.Contains(t, message, oversizedTail)
			assert.NotContains(t, message, oversizedHead)
		})
	}
}

type namedString struct {
	name  string
	value string
}

func badManifestPaths() []namedString {
	return []namedString{
		{name: "empty", value: ""},
		{name: "absolute", value: "/a"},
		{name: "backslash", value: `a\b`},
		{name: "parent traversal", value: "../a"},
		{name: "inner parent traversal", value: "a/../b"},
		{name: "double slash", value: "a//b"},
		{name: "inner dot segment", value: "a/./b"},
		{name: "trailing slash", value: "a/"},
		{name: "single dot", value: "."},
		{name: "leading dot slash", value: "./a"},
	}
}

// reservedSpellings spells the reserved names as a file system that folds
// case and normalization reads them alike.
func reservedSpellings() []namedString {
	return []namedString{
		{name: "manifest in capitals", value: "MORPHIC.MANIFEST.JSON"},
		{name: "under the pending manifest in title case", value: "Morphic.Manifest.Pending.json/x"},
		{name: "pending temporary file in capitals", value: ".MORPHIC.MANIFEST.PENDING.JSON.TMP"},
		{name: "manifest with a long s", value: "morphic.manife\u017ft.json"},
		{name: "pending temporary file with two long s", value: ".morphic.manife\u017ft.pending.j\u017fon.tmp"},
		{name: "manifest with an st ligature", value: "morphic.manife\ufb06.json"},
		{name: "pending temporary file with dotless i and long s", value: ".morph\u0131c.man\u0131fe\u017ft.pend\u0131ng.j\u017fon.tmp"},
		{name: "temporary file in capitals", value: ".MORPHIC.TMP"},
		{name: "temporary file below the root", value: "models/deep/.morphic.tmp"},
		{name: "temporary file as a directory below the root", value: "models/.Morph\u0131c.tmp/a.go"},
	}
}

// TestDecode_AllocatesAtMostTwiceALongSegment decodes a manifest whose one
// path is 1 MiB of combining marks, and one where they follow a dot below the
// root, each of which a reserved-name check would fold were its length not
// bounded, and holds what the decode allocates to twice the input, the fewest
// of three runs. It does not run in parallel, since the count is process-wide.
func TestDecode_AllocatesAtMostTwiceALongSegment(t *testing.T) {
	previous := runtime.GOMAXPROCS(1)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
	for _, prefix := range []string{"", "a/."} {
		raw := []byte(`{"schemaVersion":1,"target":"go","optionsVersion":1,"inputs":{"documentDigest":"d","planDigest":"p","morphicBuild":"e","configDigest":"c"},` +
			`"files":[{"path":"` + prefix + strings.Repeat("\u0301", 1<<19) + `","digest":"` + digestAlpha + `"}]}`)
		fewest := uint64(math.MaxUint64)
		for range 3 {
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			_, err := manifest.Decode(raw)
			runtime.ReadMemStats(&after)
			require.NoError(t, err)
			fewest = min(fewest, after.TotalAlloc-before.TotalAlloc)
		}
		assert.LessOrEqual(t, fewest, uint64(2*len(raw)), "bytes allocated decoding %d bytes of marks after %q", len(raw), prefix)
	}
}

// TestFold_LeavesEachReservedNameAsWritten pins that each reserved name is its
// own fold, which comparing a path's fold to the name alone relies on.
func TestFold_LeavesEachReservedNameAsWritten(t *testing.T) {
	t.Parallel()
	for _, name := range []string{manifest.FileName, manifest.PendingName, manifest.PendingTemporaryName, manifest.TemporaryName} {
		assert.Equal(t, name, pathfold.Fold(name))
	}
}

// TestFold_BeginsWithADotOnlyWhereANameDoes holds the fold of every character
// but a dot to beginning otherwise, which not folding a segment that begins
// with none relies on: a fold orders marks among themselves alone, so what a
// name's fold begins with is what its first character's does.
func TestFold_BeginsWithADotOnlyWhereANameDoes(t *testing.T) {
	t.Parallel()
	for character := range unicode.MaxRune + 1 {
		if character != '.' && strings.HasPrefix(pathfold.Fold(string(character)), ".") {
			t.Errorf("%U folds to a name beginning with a dot", character)
		}
	}
}

func badManifestDigests() []namedString {
	return []namedString{
		{name: "empty", value: ""},
		{name: "prefix only", value: "sha256:"},
		{name: "63 hex chars", value: "sha256:" + strings.Repeat("a", 63)},
		{name: "65 hex chars", value: "sha256:" + strings.Repeat("a", 65)},
		{name: "64 chars holding a lowercase non-hex letter", value: "sha256:" + strings.Repeat("a", 63) + "g"},
		{name: "64 uppercase hex chars", value: "sha256:" + strings.Repeat("A", 64)},
		{name: "sha1 algorithm", value: "sha1:" + strings.Repeat("a", 40)},
		{name: "missing algorithm prefix", value: strings.Repeat("a", 64)},
	}
}

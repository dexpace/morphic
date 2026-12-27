// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package manifest_test

import (
	"fmt"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/pathfmt"
)

const (
	// reservedNameRule is what ValidatePath says of a path whose first segment
	// folds to a reserved manifest name.
	reservedNameRule = "uses a reserved manifest name"
	// temporaryNameRule is what ValidatePath says of a path any segment of
	// which folds to the reserved temporary file name.
	temporaryNameRule = "uses the reserved temporary file name .morphic.tmp"
)

// refusedPath is a path ValidatePath refuses and the rule its error names.
type refusedPath struct {
	name string
	path string
	rule string
}

func refusedPaths() []refusedPath {
	return []refusedPath{
		{name: "empty", path: "", rule: "is not clean"},
		{name: "single dot", path: ".", rule: "does not name a file"},
		{name: "absolute", path: "/a", rule: "is absolute"},
		{name: "parent", path: "..", rule: "climbs above the output root"},
		{name: "under the parent", path: "../a", rule: "climbs above the output root"},
		{name: "inner parent traversal", path: "a/../b", rule: "is not clean"},
		{name: "double slash", path: "a//b", rule: "is not clean"},
		{name: "inner dot segment", path: "a/./b", rule: "is not clean"},
		{name: "trailing slash", path: "a/", rule: "is not clean"},
		{name: "backslash", path: `a\b`, rule: "contains a backslash"},
		{name: "manifest", path: "morphic.manifest.json", rule: reservedNameRule},
		{name: "under the manifest in capitals", path: "MORPHIC.MANIFEST.JSON/x", rule: reservedNameRule},
		{name: "pending manifest", path: "morphic.manifest.pending.json", rule: reservedNameRule},
		{name: "pending temporary file", path: ".morphic.manifest.pending.json.tmp", rule: reservedNameRule},
		{name: "temporary file", path: ".morphic.tmp", rule: temporaryNameRule},
		{name: "temporary file below the root, in capitals", path: "models/deep/.MORPHIC.TMP", rule: temporaryNameRule},
		{name: "temporary file as a directory", path: "models/.Morphic.tmp/a.go", rule: temporaryNameRule},
		{name: "temporary file with a dotless i", path: "a/.morph\u0131c.tmp", rule: temporaryNameRule},
	}
}

func admittedPaths() []namedString {
	return []namedString{
		{name: "one segment", value: "a"},
		{name: "two segments", value: "a/b.go"},
		{name: "two dots before a name", value: "..a"},
		{name: "two dots inside a segment", value: "a..b/c"},
		{name: "names beginning and ending as the temporary file's", value: ".morphic.tmp2/x.morphic.tmp"},
	}
}

// windowsSyntaxPaths are paths ValidatePath admits on every host, though
// Windows path syntax reads them as a device or a drive, so filepath.IsLocal
// refuses them there.
func windowsSyntaxPaths() []namedString {
	return []namedString{
		{name: "Windows device name", value: "nul"},
		{name: "Windows drive letter", value: "C:/a"},
	}
}

func TestValidatePath_Refuses(t *testing.T) {
	t.Parallel()
	for _, row := range refusedPaths() {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			err := manifest.ValidatePath(row.path)
			require.Error(t, err)
			assert.ErrorContains(t, err, fmt.Sprintf("path %s %s", pathfmt.Quote(row.path), row.rule))
		})
	}
}

func TestValidatePath_Admits(t *testing.T) {
	t.Parallel()
	for _, row := range slices.Concat(admittedPaths(), windowsSyntaxPaths()) {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			assert.NoError(t, manifest.ValidatePath(row.value))
		})
	}
}

// TestValidatePath_AgreesWithIsLocalOnThisHost holds ValidatePath's lexical
// rule to filepath.IsLocal over the rows of both tests above that are clean,
// hold no backslash, are not "." and hold no reserved name, which leaves
// IsLocal alone to decide. IsLocal reads the host's syntax, so the rows of
// windowsSyntaxPaths, which ValidatePath admits by design and IsLocal refuses
// on Windows, are left out there; generation does not run on Windows
// (docs/emitters/write-integrate.md#where-generation-runs).
func TestValidatePath_AgreesWithIsLocalOnThisHost(t *testing.T) {
	t.Parallel()
	candidates := make([]string, 0, len(refusedPaths())+len(admittedPaths())+len(windowsSyntaxPaths()))
	for _, row := range refusedPaths() {
		if row.rule != reservedNameRule && row.rule != temporaryNameRule {
			candidates = append(candidates, row.path)
		}
	}
	for _, row := range admittedPaths() {
		candidates = append(candidates, row.value)
	}
	if runtime.GOOS != "windows" {
		for _, row := range windowsSyntaxPaths() {
			candidates = append(candidates, row.value)
		}
	}

	comparedByVerdict := map[bool]int{}
	for _, candidate := range candidates {
		if path.Clean(candidate) != candidate || strings.Contains(candidate, `\`) || candidate == "." {
			continue
		}
		isLocal := filepath.IsLocal(filepath.FromSlash(candidate))
		comparedByVerdict[isLocal]++
		assert.Equal(t, isLocal, manifest.ValidatePath(candidate) == nil, "%q", candidate)
	}
	assert.Positive(t, comparedByVerdict[true], "paths IsLocal admits")
	assert.Positive(t, comparedByVerdict[false], "paths IsLocal refuses")
}

// TestDecode_TellsApartTheLongPathsItRefuses holds two manifests each listing
// a bad digest at a path sharing a head past 64 characters to two errors, each
// naming its own file, which a quote keeping a path's head makes one.
func TestDecode_TellsApartTheLongPathsItRefuses(t *testing.T) {
	t.Parallel()
	refusal := func(file string) string {
		listed := strings.Repeat("models/", 12) + file
		_, err := manifest.Decode(fmt.Appendf(nil, `{"schemaVersion":1,"target":"go","optionsVersion":1,`+
			`"inputs":{"documentDigest":"d","planDigest":"p","morphicBuild":"e","configDigest":"c"},"files":[{"path":%q,"digest":"none"}]}`, listed))
		require.Error(t, err)
		return err.Error()
	}
	user, order := refusal("user.go"), refusal("order.go")
	assert.Contains(t, user, `models/user.go" has invalid digest "none"`)
	assert.NotEqual(t, user, order)
}

func TestValidateInputs_RefusesEmptyFields(t *testing.T) {
	t.Parallel()
	assert.NoError(t, manifest.ValidateInputs(manifest.Inputs{DocumentDigest: "d", PlanDigest: "p", MorphicBuild: "e", ConfigDigest: "c"}))

	noisy := strings.Repeat("A", 200) + "\x1b[2J\ninjected"
	for _, tc := range []struct {
		inputs manifest.Inputs
		name   string
		want   string
	}{
		{name: "empty documentDigest", inputs: manifest.Inputs{PlanDigest: noisy, MorphicBuild: "e", ConfigDigest: "c"}, want: "inputs.documentDigest is empty"},
		{name: "empty planDigest", inputs: manifest.Inputs{DocumentDigest: noisy, MorphicBuild: "e", ConfigDigest: "c"}, want: "inputs.planDigest is empty"},
		{name: "empty morphicBuild", inputs: manifest.Inputs{DocumentDigest: noisy, PlanDigest: "p", ConfigDigest: "c"}, want: "inputs.morphicBuild is empty"},
		{name: "empty configDigest", inputs: manifest.Inputs{DocumentDigest: noisy, PlanDigest: "p", MorphicBuild: "e"}, want: "inputs.configDigest is empty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := manifest.ValidateInputs(tc.inputs)
			require.EqualError(t, err, tc.want)
			assert.NotContains(t, err.Error(), "AAAA")
			assert.NotContains(t, err.Error(), "\x1b")
		})
	}
}

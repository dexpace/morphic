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
	"github.com/dexpace/morphic/pathfold"
)

// The rules CheckPath holds a path to, as its error names them.
const (
	backslashRule    = "contains a backslash"
	notCleanRule     = "is not clean"
	notAFileRule     = "does not name a file"
	absoluteRule     = "is absolute"
	climbsRule       = "climbs above the output root"
	reservedNameRule = "uses a reserved manifest name"
)

// refusedPath is a path CheckPath refuses and the rule its error names.
type refusedPath struct {
	name string
	path string
	rule string
}

func refusedPaths() []refusedPath {
	return []refusedPath{
		{name: "empty", path: "", rule: notCleanRule},
		{name: "single dot", path: ".", rule: notAFileRule},
		{name: "absolute", path: "/a", rule: absoluteRule},
		{name: "parent", path: "..", rule: climbsRule},
		{name: "under the parent", path: "../a", rule: climbsRule},
		{name: "inner parent traversal", path: "a/../b", rule: notCleanRule},
		{name: "double slash", path: "a//b", rule: notCleanRule},
		{name: "inner dot segment", path: "a/./b", rule: notCleanRule},
		{name: "trailing slash", path: "a/", rule: notCleanRule},
		{name: "backslash", path: `a\b`, rule: backslashRule},
		{name: "manifest", path: "morphic.manifest.json", rule: reservedNameRule},
		{name: "under the manifest in capitals", path: "MORPHIC.MANIFEST.JSON/x", rule: reservedNameRule},
		{name: "pending manifest", path: "morphic.manifest.pending.json", rule: reservedNameRule},
		{name: "pending temporary file", path: ".morphic.manifest.pending.json.tmp", rule: reservedNameRule},
	}
}

func admittedPaths() []namedString {
	return []namedString{
		{name: "one segment", value: "a"},
		{name: "two segments", value: "a/b.go"},
		{name: "two dots before a name", value: "..a"},
		{name: "two dots inside a segment", value: "a..b/c"},
	}
}

// pathRule is one rule CheckPath holds a path to: the words its error names,
// and whether a path breaks it, read apart from every other rule.
type pathRule struct {
	words  string
	breaks func(listedPath string) bool
}

// pathRules returns CheckPath's rules in the order its doc lists them.
func pathRules() []pathRule {
	return []pathRule{
		{words: backslashRule, breaks: func(listedPath string) bool { return strings.ContainsRune(listedPath, '\\') }},
		{words: notCleanRule, breaks: func(listedPath string) bool { return path.Clean(listedPath) != listedPath }},
		{words: notAFileRule, breaks: func(listedPath string) bool { return listedPath == "." }},
		{words: absoluteRule, breaks: func(listedPath string) bool { return strings.HasPrefix(listedPath, "/") }},
		{words: climbsRule, breaks: func(listedPath string) bool {
			return listedPath == ".." || strings.HasPrefix(listedPath, "../")
		}},
		{words: reservedNameRule, breaks: namesAReservedFile},
	}
}

// namesAReservedFile reports whether listedPath's first segment folds to a
// name the manifest reserves.
func namesAReservedFile(listedPath string) bool {
	first, _, _ := strings.Cut(listedPath, "/")
	reserved := []string{manifest.FileName, manifest.PendingName, manifest.PendingTemporaryName}
	return slices.Contains(reserved, pathfold.Fold(first))
}

// rulePair is two of CheckPath's rules, by their words, the earlier in its
// doc's order first.
type rulePair struct {
	earlier, later string
}

// pathsBreakingTwoRules returns a path breaking each two rules one path can
// break together.
func pathsBreakingTwoRules() map[rulePair]string {
	return map[rulePair]string{
		{backslashRule, notCleanRule}:     `a\b//c`,
		{backslashRule, absoluteRule}:     `/a\b`,
		{backslashRule, climbsRule}:       `../a\b`,
		{backslashRule, reservedNameRule}: `morphic.manifest.json/a\b`,
		{notCleanRule, absoluteRule}:      "/a//b",
		{notCleanRule, climbsRule}:        "../a//b",
		{notCleanRule, reservedNameRule}:  "morphic.manifest.json//a",
	}
}

// rulesThatCannotMeet returns why no path breaks each other two rules.
func rulesThatCannotMeet() map[rulePair]string {
	return map[rulePair]string{
		{backslashRule, notAFileRule}:    `"." holds no backslash`,
		{notCleanRule, notAFileRule}:     `"." is clean`,
		{notAFileRule, absoluteRule}:     `"." does not start with "/"`,
		{notAFileRule, climbsRule}:       `"." neither is ".." nor starts with "../"`,
		{notAFileRule, reservedNameRule}: `"." folds to no reserved name`,
		{absoluteRule, climbsRule}:       `a path starting with "/" neither is ".." nor starts with "../"`,
		{absoluteRule, reservedNameRule}: "an absolute path's first segment is empty, and folds to no reserved name",
		{climbsRule, reservedNameRule}:   `a path that climbs has ".." for its first segment, which folds to no reserved name`,
	}
}

// windowsSyntaxPaths are paths CheckPath admits on every host, though Windows
// path syntax reads them as a device or a drive, so filepath.IsLocal refuses
// them there.
func windowsSyntaxPaths() []namedString {
	return []namedString{
		{name: "Windows device name", value: "nul"},
		{name: "Windows drive letter", value: "C:/a"},
	}
}

func TestCheckPath_Refuses(t *testing.T) {
	t.Parallel()
	for _, row := range refusedPaths() {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			err := manifest.CheckPath(row.path)
			require.Error(t, err)
			assert.ErrorContains(t, err, fmt.Sprintf("path %.64q %s", row.path, row.rule))
		})
	}
}

func TestCheckPath_Admits(t *testing.T) {
	t.Parallel()
	for _, row := range slices.Concat(admittedPaths(), windowsSyntaxPaths()) {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			assert.NoError(t, manifest.CheckPath(row.value))
		})
	}
}

// TestCheckPath_NamesTheFirstRuleBroken holds CheckPath to naming, of the
// rules a path breaks, the first its doc lists, over a path breaking each two
// rules that can meet and every path the tests above refuse or admit. Each two
// rules have such a path or a reason they cannot meet, so a rule added to
// pathRules fails here until each of its pairs is settled.
func TestCheckPath_NamesTheFirstRuleBroken(t *testing.T) {
	t.Parallel()
	rules := pathRules()
	breaking, cannotMeet := pathsBreakingTwoRules(), rulesThatCannotMeet()
	settled := 0
	for index, earlier := range rules {
		for _, later := range rules[index+1:] {
			pair := rulePair{earlier: earlier.words, later: later.words}
			listedPath, meets := breaking[pair]
			_, cannot := cannotMeet[pair]
			if meets == cannot {
				t.Errorf("%q and %q need one of a path breaking both and a reason they cannot meet", earlier.words, later.words)
				continue
			}
			settled++
			if cannot {
				continue
			}
			t.Run(earlier.words+" before "+later.words, func(t *testing.T) {
				require.Truef(t, earlier.breaks(listedPath) && later.breaks(listedPath), "%q breaks not both", listedPath)
				assertNamesTheFirstRule(t, rules, listedPath)
			})
		}
	}
	assert.Equal(t, len(breaking)+len(cannotMeet), settled, "a path or a reason names no two rules in their order")
	for _, listedPath := range checkedPaths() {
		assertNamesTheFirstRule(t, rules, listedPath)
	}
}

// assertNamesTheFirstRule asserts CheckPath names, of rules, the first
// listedPath breaks, and admits it where it breaks none.
func assertNamesTheFirstRule(t *testing.T, rules []pathRule, listedPath string) {
	t.Helper()
	err := manifest.CheckPath(listedPath)
	index := slices.IndexFunc(rules, func(rule pathRule) bool { return rule.breaks(listedPath) })
	if index < 0 {
		assert.NoErrorf(t, err, "%q breaks no rule", listedPath)
		return
	}
	assert.ErrorContainsf(t, err, fmt.Sprintf("path %.64q %s", listedPath, rules[index].words), "of the rules %q breaks", listedPath)
}

// checkedPaths returns each path TestCheckPath_Refuses and
// TestCheckPath_Admits hold CheckPath to.
func checkedPaths() []string {
	refused, admitted := refusedPaths(), slices.Concat(admittedPaths(), windowsSyntaxPaths())
	paths := make([]string, 0, len(refused)+len(admitted))
	for _, row := range refused {
		paths = append(paths, row.path)
	}
	for _, row := range admitted {
		paths = append(paths, row.value)
	}
	return paths
}

// TestCheckPath_AgreesWithIsLocalOnThisHost holds CheckPath's lexical rule to
// filepath.IsLocal over the rows of both tests above that are clean, hold no
// backslash, are not "." and name no reserved manifest file, which leaves
// IsLocal alone to decide. IsLocal reads the host's syntax, so the rows of
// windowsSyntaxPaths, which CheckPath admits by design and IsLocal refuses on
// Windows, are left out there; generation does not run on Windows
// (docs/emitters/write-integrate.md#where-generation-runs).
func TestCheckPath_AgreesWithIsLocalOnThisHost(t *testing.T) {
	t.Parallel()
	candidates := make([]string, 0, len(refusedPaths())+len(admittedPaths())+len(windowsSyntaxPaths()))
	for _, row := range refusedPaths() {
		if row.rule != reservedNameRule {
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
		assert.Equal(t, isLocal, manifest.CheckPath(candidate) == nil, "%q", candidate)
	}
	assert.Positive(t, comparedByVerdict[true], "paths IsLocal admits")
	assert.Positive(t, comparedByVerdict[false], "paths IsLocal refuses")
}

// TestMaxFileNameBytes_LeavesRoomForATemporaryName holds the dot, a file name
// of MaxFileNameBytes and the up to 19 digits a temporary name adds
// (docs/emitters/write-integrate.md) to one segment's bytes.
func TestMaxFileNameBytes_LeavesRoomForATemporaryName(t *testing.T) {
	t.Parallel()
	const temporaryDigits = 19
	assert.Equal(t, pathfold.MaxSegmentBytes, len(".")+manifest.MaxFileNameBytes+temporaryDigits)
}
